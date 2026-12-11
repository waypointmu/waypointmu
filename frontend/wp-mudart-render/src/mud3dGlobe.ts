// The globe of a version 2 model (gmcpkg/mud3d FORMAT.md, "The globe"): a ball drawn per pixel from a grid of slot
// numbers. This is the same drawing as the engine's (waypointmu/ui/mud3d/globe.go), for the Studio's own view.
// Only erasable TypeScript syntax, so Node can run this file directly.

export interface Globe {
  r: number;
  squash: number;
  tilt: number;
  rings: number;
  seg: number;
  cells: Uint8Array;
  smooth: number;
  warp: number;
  limb: number;
  light: [number, number] | null;
  unlit: boolean;
  corona: { slot: number; size: number; strength: number; } | null;
  clouds: { slot: number; rings: number; seg: number; cells: Uint8Array; } | null;
  ring: { inner: number; outer: number; slot: number; bands: Uint8Array; } | null;
}

/** Raw deflate (RFC 1951), the whole stream, to exactly `want` bytes; anything else throws. */
export function inflateRaw(src: Uint8Array, want: number): Uint8Array {
  const out = new Uint8Array(want);
  let o = 0;
  let pos = 0;
  let bit = 0;
  const need = (): number => {
    if (pos >= src.length) throw new Error('mud3d: bad globe');
    const b = (src[pos] >> bit) & 1;
    if (++bit === 8) { bit = 0; pos++; }
    return b;
  };
  const bits = (n: number): number => { let v = 0; for (let i = 0; i < n; i++) v |= need() << i; return v; };
  const build = (lens: number[]): { count: number[]; symbol: number[]; } => {
    const count = new Array(16).fill(0);
    for (const l of lens) count[l]++;
    count[0] = 0;
    const offs = new Array(16).fill(0);
    for (let i = 1; i < 16; i++) offs[i] = offs[i - 1] + count[i - 1];
    const symbol = new Array(lens.length).fill(0);
    lens.forEach((l, s) => { if (l) symbol[offs[l]++] = s; });
    return { count, symbol };
  };
  const decode = (h: { count: number[]; symbol: number[]; }): number => {
    let code = 0, first = 0, index = 0;
    for (let len = 1; len < 16; len++) {
      code |= need();
      const c = h.count[len];
      if (code - c < first) return h.symbol[index + (code - first)];
      index += c; first += c; first <<= 1; code <<= 1;
    }
    throw new Error('mud3d: bad globe');
  };
  const LBASE = [3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 15, 17, 19, 23, 27, 31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258];
  const LEXT = [0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0];
  const DBASE = [1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577];
  const DEXT = [0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13];
  let last = 0;
  while (!last) {
    last = bits(1);
    const type = bits(2);
    if (type === 0) {
      if (bit) { bit = 0; pos++; }
      if (pos + 4 > src.length) throw new Error('mud3d: bad globe');
      const len = src[pos] | (src[pos + 1] << 8);
      pos += 4;
      if (pos + len > src.length || o + len > want) throw new Error('mud3d: bad globe');
      out.set(src.subarray(pos, pos + len), o);
      o += len; pos += len;
      continue;
    }
    if (type === 3) throw new Error('mud3d: bad globe');
    let lit: { count: number[]; symbol: number[]; };
    let dist: { count: number[]; symbol: number[]; };
    if (type === 1) {
      const l = new Array(288).fill(8);
      for (let i = 144; i < 256; i++) l[i] = 9;
      for (let i = 256; i < 280; i++) l[i] = 7;
      lit = build(l);
      dist = build(new Array(30).fill(5));
    } else {
      const nlen = bits(5) + 257, ndist = bits(5) + 1, ncode = bits(4) + 4;
      const order = [16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15];
      const lens = new Array(19).fill(0);
      for (let i = 0; i < ncode; i++) lens[order[i]] = bits(3);
      const cl = build(lens);
      const all: number[] = [];
      while (all.length < nlen + ndist) {
        const sym = decode(cl);
        if (sym < 16) all.push(sym);
        else {
          let prev = 0, rep: number;
          if (sym === 16) { if (!all.length) throw new Error('mud3d: bad globe'); prev = all[all.length - 1]; rep = 3 + bits(2); }
          else if (sym === 17) rep = 3 + bits(3);
          else rep = 11 + bits(7);
          if (all.length + rep > nlen + ndist) throw new Error('mud3d: bad globe');
          for (let i = 0; i < rep; i++) all.push(prev);
        }
      }
      lit = build(all.slice(0, nlen));
      dist = build(all.slice(nlen));
    }
    for (;;) {
      const sym = decode(lit);
      if (sym < 256) { if (o >= want) throw new Error('mud3d: bad globe'); out[o++] = sym; }
      else if (sym === 256) break;
      else {
        const s = sym - 257;
        if (s >= 29) throw new Error('mud3d: bad globe');
        const len = LBASE[s] + bits(LEXT[s]);
        const ds = decode(dist);
        if (ds >= 30) throw new Error('mud3d: bad globe');
        const d = DBASE[ds] + bits(DEXT[ds]);
        if (d > o || o + len > want) throw new Error('mud3d: bad globe');
        for (let i = 0; i < len; i++) { out[o] = out[o - d]; o++; }
      }
    }
  }
  if (o !== want) throw new Error('mud3d: bad globe');
  return out;
}

const unbase64 = (s: string): Uint8Array => {
  if (typeof s !== 'string' || !/^[A-Za-z0-9+/]*={0,2}$/.test(s)) throw new Error('mud3d: bad globe');
  const bin = atob(s);
  return Uint8Array.from(bin, (c) => c.charCodeAt(0));
};

const num = (v: unknown, lo: number, hi: number, def: number | null = null): number => {
  if (v === undefined || v === null) { if (def !== null) return def; throw new Error('mud3d: bad globe'); }
  if (typeof v !== 'number' || !(v >= lo && v <= hi)) throw new Error('mud3d: bad globe');
  return v;
};

const grid = (o: any, max: number): { rings: number; seg: number; cells: Uint8Array; } => {
  const rings = num(o.rings, 1, 128);
  const seg = num(o.seg, 1, 256);
  if (!Number.isInteger(rings) || !Number.isInteger(seg)) throw new Error('mud3d: bad globe');
  const cells = inflateRaw(unbase64(o.cells), rings * seg);
  if (max >= 0) for (const c of cells) if (c >= max) throw new Error('mud3d: bad globe');
  return { rings, seg, cells };
};

export function parseGlobe(g: any, slotNames: string[]): Globe {
  if (!g || typeof g !== 'object') throw new Error('mud3d: bad globe');
  const slot = (name: unknown): number => {
    const i = slotNames.indexOf(name as string);
    if (i < 0) throw new Error('mud3d: bad globe');
    return i;
  };
  const base = grid(g, slotNames.length);
  const out: Globe = { r: num(g.r, 0.001, 1e7), squash: num(g.squash, 0, 0.5, 0), tilt: num(g.tilt, -90, 90, 0), ...base,
    smooth: num(g.smooth, 0, 1, 0.6), warp: num(g.warp, 0, 1, 0), limb: num(g.limb, 0, 1, 0.6), light: null, unlit: g.unlit === true, corona: null, clouds: null, ring: null };
  if (g.unlit != null && typeof g.unlit !== 'boolean') throw new Error('mud3d: bad globe');
  if (g.corona != null) out.corona = { slot: slot(g.corona.slot), size: num(g.corona.size, 1.01, 20), strength: num(g.corona.strength, 0, 1) };
  if (g.light != null) {
    if (!Array.isArray(g.light) || g.light.length !== 2) throw new Error('mud3d: bad globe');
    out.light = [num(g.light[0], -360, 360), num(g.light[1], -90, 90)];
  }
  if (g.clouds != null) out.clouds = { slot: slot(g.clouds.slot), ...grid(g.clouds, -1) };
  if (g.ring != null) {
    const bands = g.ring.bands == null ? new Uint8Array(0) : unbase64(g.ring.bands);
    if (g.ring.bands != null && (bands.length < 1 || bands.length > 64)) throw new Error('mud3d: bad globe');
    const inner = num(g.ring.inner, 1, 20), outer = num(g.ring.outer, 1, 20);
    if (outer <= inner) throw new Error('mud3d: bad globe');
    out.ring = { inner, outer, slot: slot(g.ring.slot), bands };
  }
  return out;
}

export const globeExtent = (g: Globe): number => Math.max(g.ring ? g.r * g.ring.outer : g.r, g.corona ? g.r * g.corona.size : 0);

type V3 = [number, number, number];
type Rgb = [number, number, number];
const dot = (a: V3, b: V3): number => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const norm = (a: V3): V3 => { const l = Math.hypot(a[0], a[1], a[2]) || 1; return [a[0] / l, a[1] / l, a[2] / l]; };
const smoothstep = (lo: number, hi: number, x: number): number => {
  if (hi === lo) return x < lo ? 0 : 1;
  const t = Math.max(0, Math.min(1, (x - lo) / (hi - lo)));
  return t * t * (3 - 2 * t);
};
const hash2 = (x: number, y: number): number => {
  let h = (Math.imul(x, 0x27d4eb2d) ^ Math.imul(y, 0x165667b1)) >>> 0;
  h ^= h >>> 15; h = Math.imul(h, 0x85ebca6b) >>> 0; h ^= h >>> 13; h = Math.imul(h, 0xc2b2ae35) >>> 0; h ^= h >>> 16;
  return (h >>> 0) / 4294967295;
};
const vnoise = (x: number, y: number): number => {
  const ix = Math.floor(x), iy = Math.floor(y);
  let fx = x - ix, fy = y - iy;
  fx = fx * fx * (3 - 2 * fx); fy = fy * fy * (3 - 2 * fy);
  const a = hash2(ix, iy), b = hash2(ix + 1, iy), c = hash2(ix, iy + 1), e = hash2(ix + 1, iy + 1);
  return (a * (1 - fx) + b * fx) * (1 - fy) + (c * (1 - fx) + e * fx) * fy;
};
const bspline = (t: number): [number, number, number, number] => {
  const t2 = t * t, t3 = t2 * t;
  return [(1 - 3 * t + 3 * t2 - t3) / 6, (4 - 6 * t2 + 3 * t3) / 6, (1 + 3 * t + 3 * t2 - 3 * t3) / 6, t3 / 6];
};
const hexRgb = (c: string): Rgb => [parseInt(c.slice(1, 3), 16), parseInt(c.slice(3, 5), 16), parseInt(c.slice(5, 7), 16)];
const mixc = (a: Rgb, b: Rgb, t: number): Rgb => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];
/** A ramp (highlight, mid, shadow) at t from 0 (shadow) to 1 (highlight). */
const rampAt = (c: Rgb[], t: number): Rgb => (t >= 0.5 ? mixc(c[1], c[0], (t - 0.5) * 2) : mixc(c[2], c[1], t * 2));

export interface GlobeOptions {
  az: number;
  el: number;
  width: number;
  height: number;
  scale: number; // pixels per model unit
  ramps: Rgb[][]; // per slot: highlight, mid, shadow
  halo?: Rgb | null;
  samples?: number; // per side, default 2
}

/** The globe's RGBA picture, premultiplied-free (straight alpha), width x height. */
export function renderGlobe(g: Globe, o: GlobeOptions): Uint8ClampedArray<ArrayBuffer> {
  const { width: W, height: H } = o;
  const out = new Uint8ClampedArray(W * H * 4);
  const a = (o.az * Math.PI) / 180, e = (o.el * Math.PI) / 180;
  const ca = Math.cos(a), sa = Math.sin(a), ce = Math.cos(e), se = Math.sin(e);
  const right: V3 = [sa, -ca, 0], up: V3 = [-se * ca, -se * sa, ce], dir: V3 = [ce * ca, ce * sa, se];
  let light: V3;
  if (g.light) {
    const la = (g.light[0] * Math.PI) / 180, le = (g.light[1] * Math.PI) / 180;
    light = [Math.cos(le) * Math.cos(la), Math.cos(le) * Math.sin(la), Math.sin(le)];
  } else light = norm([0, 1, 2].map((i) => -0.42 * right[i] + 0.6 * up[i] + 0.68 * dir[i]) as V3);
  const tilt = (g.tilt * Math.PI) / 180;
  const ct = Math.cos(tilt), st = Math.sin(tilt);
  const axis: V3 = [0, -st, ct];
  const k = 1 - g.squash;
  const R = g.r;
  const body = (p: V3): V3 => [p[0], ct * p[1] + st * p[2], -st * p[1] + ct * p[2]];
  const pixel = 1 / o.scale;
  const cellAt = (x: number, y: number): number => g.cells[Math.max(0, Math.min(g.rings - 1, y)) * g.seg + (((x % g.seg) + g.seg) % g.seg)];

  const sample = (x0: number, y0: number, t: number): Rgb => {
    let x = x0, y = y0;
    if (g.warp > 0) {
      x += (vnoise(x * 0.33, y * 0.33) - 0.5) * 2 * g.warp * 1.6;
      y += (vnoise(x * 0.33 + 17.3, y * 0.33 + 5.1) - 0.5) * 2 * g.warp * 1.6;
    }
    if (g.smooth <= 0.001) return rampAt(o.ramps[cellAt(Math.floor(x), Math.floor(y))], t);
    const fx = x - 0.5, fy = y - 0.5;
    const ix = Math.floor(fx), iy = Math.floor(fy);
    const wx = bspline(fx - ix), wy = bspline(fy - iy);
    const slots: number[] = [];
    const weights: number[] = [];
    for (let j = 0; j < 4; j++) {
      for (let i = 0; i < 4; i++) {
        const s = cellAt(ix + i - 1, iy + j - 1);
        let kk = slots.indexOf(s);
        if (kk < 0) { slots.push(s); weights.push(0); kk = slots.length - 1; }
        weights[kk] += wx[i] * wy[j];
      }
    }
    if (slots.length === 1) return rampAt(o.ramps[slots[0]], t);
    const p = 1 + 40 * Math.pow(1 - g.smooth, 3);
    let sum = 0;
    for (let i = 0; i < weights.length; i++) { weights[i] = Math.pow(weights[i], p); sum += weights[i]; }
    let r = 0, gg = 0, b = 0;
    for (let i = 0; i < slots.length; i++) {
      const c = rampAt(o.ramps[slots[i]], t);
      const w = weights[i] / sum;
      r += c[0] * w; gg += c[1] * w; b += c[2] * w;
    }
    return [r, gg, b];
  };
  const density = (c: NonNullable<Globe['clouds']>, x: number, y: number): number => {
    const fx = x - 0.5, fy = y - 0.5;
    const ix = Math.floor(fx), iy = Math.floor(fy);
    const wx = bspline(fx - ix), wy = bspline(fy - iy);
    let sum = 0;
    for (let j = 0; j < 4; j++) {
      for (let i = 0; i < 4; i++) {
        const xi = (((ix + i - 1) % c.seg) + c.seg) % c.seg;
        const yi = Math.max(0, Math.min(c.rings - 1, iy + j - 1));
        sum += (wx[i] * wy[j] * c.cells[yi * c.seg + xi]) / 255;
      }
    }
    return sum;
  };
  const hit = (o3: V3): number | null => {
    const ob = body(o3), db = body(dir);
    ob[2] /= k; db[2] /= k;
    const aa = dot(db, db), b = dot(ob, db), c = dot(ob, ob) - R * R;
    const disc = b * b - aa * c;
    return disc < 0 ? null : (-b + Math.sqrt(disc)) / aa;
  };
  const ringAt = (o3: V3): { c: Rgb; alpha: number; t: number; } | null => {
    const rg = g.ring;
    if (!rg) return null;
    const den = dot(dir, axis);
    if (Math.abs(den) < 1e-4) return null;
    const t = -dot(o3, axis) / den;
    const h: V3 = [o3[0] + t * dir[0], o3[1] + t * dir[1], o3[2] + t * dir[2]];
    const rho = Math.hypot(h[0], h[1], h[2]) / R;
    const soft = Math.max(0.002, (1.2 * pixel) / R);
    if (rho < rg.inner - soft || rho > rg.outer + soft) return null;
    let alpha = smoothstep(rg.inner - soft, rg.inner + soft, rho) * (1 - smoothstep(rg.outer - soft, rg.outer + soft, rho));
    const n = rg.bands.length;
    if (n > 0) {
      const f = ((rho - rg.inner) / (rg.outer - rg.inner)) * n;
      const i = Math.max(0, Math.min(n - 1, Math.floor(f - 0.5)));
      const j = Math.min(n - 1, i + 1);
      const fr = Math.max(0, Math.min(1, f - 0.5 - i));
      alpha *= (rg.bands[i] * (1 - fr) + rg.bands[j] * fr) / 255;
    }
    if (alpha < 0.004) return null;
    let shade = 0.3 + 0.55 * Math.abs(dot(axis, light));
    if (dot(h, light) < 0) {
      const hb = body(h), lb = body(light);
      hb[2] /= k; lb[2] /= k;
      const aa = dot(lb, lb), bb = dot(hb, lb), cc = dot(hb, hb) - R * R;
      if (bb * bb - aa * cc > 0 && bb < 0) shade *= 0.32;
    }
    return { c: rampAt(o.ramps[rg.slot], Math.min(1, shade)), alpha, t };
  };
  const shade = (u: number, w: number): { c: Rgb; a: number; } => {
    const o3: V3 = [u * right[0] + w * up[0], u * right[1] + w * up[1], u * right[2] + w * up[2]];
    const ts = hit(o3);
    let c: Rgb = [0, 0, 0];
    let cover = 0;
    if (ts !== null) {
      const p: V3 = [o3[0] + ts * dir[0], o3[1] + ts * dir[1], o3[2] + ts * dir[2]];
      const pb = body(p);
      const q: V3 = [pb[0] / R, pb[1] / R, pb[2] / (R * k)];
      const lat = Math.asin(Math.max(-1, Math.min(1, q[2])));
      const lon = Math.atan2(q[1], q[0]);
      const nb = norm([pb[0], pb[1], pb[2] / (k * k)]);
      const n: V3 = [nb[0], ct * nb[1] - st * nb[2], st * nb[1] + ct * nb[2]];
      const diffuse = dot(n, light);
      const facing = Math.max(0, dot(n, dir));
      const t = g.unlit ? 0.62 + 0.3 * facing : 0.12 + 0.88 * Math.max(0, Math.min(1, (diffuse + 0.12) / 1.0));
      c = sample((lon / (2 * Math.PI) + 0.5) * g.seg, (0.5 - lat / Math.PI) * g.rings, t);
      if (g.clouds) {
        const al = smoothstep(0.42, 0.58, density(g.clouds, (lon / (2 * Math.PI) + 0.5) * g.clouds.seg, (0.5 - lat / Math.PI) * g.clouds.rings)) * 0.92;
        if (al > 0) c = mixc(c, rampAt(o.ramps[g.clouds.slot], Math.min(1, t + 0.08)), al);
      }
      if (g.limb > 0) {
        const f = 1 - g.limb * 0.62 * Math.pow(1 - facing, 2);
        c = [c[0] * f, c[1] * f, c[2] * f];
      }
      if (o.halo && !g.unlit) c = mixc(c, o.halo, Math.pow(1 - facing, 3) * smoothstep(-0.3, 0.4, diffuse) * 0.55);
      cover = 1;
    }
    if (g.corona && ts === null) {
      const rho = Math.max(1, Math.hypot(u, w) / R);
      if (rho < g.corona.size) {
        const kk = 1 - (rho - 1) / (g.corona.size - 1);
        const al = g.corona.strength * kk * kk * kk;
        c = rampAt(o.ramps[g.corona.slot], 0.55 + 0.4 * kk);
        if (al > 0.003) cover = al;
      }
    }
    const rg = ringAt(o3);
    if (rg && (ts === null || rg.t > ts)) {
      if (cover === 0) return { c: rg.c, a: rg.alpha };
      c = mixc(c, rg.c, rg.alpha);
    }
    return { c, a: cover };
  };

  const cx = W / 2, cy = H / 2;
  const reach = globeExtent(g) * o.scale + 3;
  const n = o.samples ?? 2;
  const x0 = Math.max(0, Math.floor(cx - reach)), x1 = Math.min(W, Math.ceil(cx + reach) + 1);
  const y0 = Math.max(0, Math.floor(cy - reach)), y1 = Math.min(H, Math.ceil(cy + reach) + 1);
  for (let y = y0; y < y1; y++) {
    for (let x = x0; x < x1; x++) {
      let sr = 0, sg = 0, sb = 0, sa = 0;
      for (let j = 0; j < n; j++) {
        for (let i = 0; i < n; i++) {
          const px = x + (i + 0.5) / n - cx;
          const py = cy - (y + (j + 0.5) / n);
          const s = shade(px * pixel, py * pixel);
          if (s.a > 0) { sr += s.c[0] * s.a; sg += s.c[1] * s.a; sb += s.c[2] * s.a; sa += s.a; }
        }
      }
      if (sa === 0) continue;
      const at = (y * W + x) * 4;
      out[at] = sr / sa; out[at + 1] = sg / sa; out[at + 2] = sb / sa; out[at + 3] = (sa / (n * n)) * 255;
    }
  }
  return out;
}

export const slotRamps = (slots: Record<string, string[]>, names: string[], pal: Record<string, unknown>): Rgb[][] =>
  names.map((name) => {
    const r = (Array.isArray(pal[name]) ? pal[name] : slots[name]) as string[];
    return [hexRgb(r[0]), hexRgb(r[1]), hexRgb(r[2])];
  });
export { hexRgb };

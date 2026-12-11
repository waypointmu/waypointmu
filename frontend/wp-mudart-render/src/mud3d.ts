// mud3d renderer: a .mud3d model -> flat SVG from any angle. No libraries, no DOM.
// The model carries a BSP tree, so the back-to-front order is exact and needs no sorting.
// Only erasable TypeScript syntax, so Node can run this file directly.

import { globeExtent, parseGlobe, type Globe } from './mud3dGlobe.ts';

export type Ramp = string[]; // [highlight, mid, shadow, rim]
export type Palette = Record<string, Ramp | string>;

/** Smooth shading (version 2 `shading`): per-corner normals, the face across each edge, and which edges are sharp enough to draw. */
export interface Smooth {
  face: Uint8Array; // 1 for a face in a smooth zone
  start: Int32Array; // the face's first corner, in the arrays below
  n: Float32Array; // three per corner: the smoothed normal
  nb: Int32Array; // per corner: the face across the edge that starts there, -1 none
  crease: Uint8Array; // per corner: that edge is sharper than CREASE_LINE (or open)
}
/** Degrees past which an edge between two faces of a smooth surface is drawn as a line. */
export const CREASE_LINE = 35;

export interface Model {
  name: string;
  title: string;
  faction: string | null;
  view: [number, number];
  artView: [number, number];
  radius: number;
  aspect: number;
  slotNames: string[];
  slots: Record<string, Ramp>;
  palettes: Record<string, Palette>;
  parts: [string, string][];
  zones: string[];
  glows: [number, string][];
  halo?: [number, string];
  kind: string; // solid unless a version 2 model says
  globe?: Globe; // a ball drawn from a grid (version 2)
  smooth?: Smooth; // zones shaded smoothly (version 2 shading)
  lineWidth: number;
  sizeM: number; // the longest real dimension in metres, 0 if unknown
  unitM: number; // metres per model unit, 0 if unknown
  verts: Float64Array;
  normals: Float64Array;
  faces: number[][];
  // BSP nodes, flattened
  nodeStart: Int32Array;
  nodeCount: Int32Array;
  nodePlane: Int32Array; // the normal that says which child is nearer, -1 for a leaf in any order
  nodeFront: Int32Array;
  nodeBack: Int32Array;
}

export interface RenderOptions {
  az: number; // heading of the viewer in degrees: 0 = from ahead, 90 = from starboard
  el: number; // elevation in degrees: 90 = from above
  width: number;
  height: number;
  zoom?: number;
  faction?: string | null;
  damage?: Iterable<string>; // zone names to light
  lines?: boolean;
  glow?: boolean;
  xray?: boolean; // show damaged zones that are hidden inside or behind the ship (default true)
  background?: 'none' | 'viewscreen' | string;
  idPrefix?: string;
  scale?: number; // pixels per model unit, instead of fitting the model to the frame
  center?: [number, number]; // where the model's origin lands, default the middle
  motion?: boolean; // the cheap pass used while turning: outline only, fewer shades, no tiny glows
  overlays?: boolean; // add hidden "<name>.z.<zone>" groups, as the sprite art has, so a damage schematic can light them
}

const isRamp = (r: unknown): r is Ramp => Array.isArray(r) && r.length >= 3 && r.every((c) => typeof c === 'string' && /^#[0-9a-fA-F]{6}$/.test(c));
const isColour = (c: unknown): c is string => typeof c === 'string' && /^(#[0-9a-fA-F]{6}|@[a-z_]+)$/.test(c);
const ints = (a: unknown): a is number[] => Array.isArray(a) && a.every((n) => Number.isInteger(n));

const pair = (v: unknown, or: [number, number]): [number, number] =>
  Array.isArray(v) && Number.isFinite(v[0]) && Number.isFinite(v[1]) ? [v[0], v[1]] : or;

function buildSmooth(faces: number[][], parts: [string, string][], normals: Float64Array, shading: any): Smooth {
  const smoothAll = shading.smooth === 'all';
  const zones = new Set<string>(Array.isArray(shading.smooth) ? shading.smooth : []);
  if (!smoothAll && zones.size === 0) throw new Error('mud3d: bad shading');
  const crease = Number.isFinite(shading.crease) ? Math.max(1, Math.min(180, shading.crease)) : 50;
  const cosCrease = Math.cos((crease * Math.PI) / 180);
  const cosLine = Math.cos((CREASE_LINE * Math.PI) / 180);
  const start = new Int32Array(faces.length);
  let total = 0;
  for (let i = 0; i < faces.length; i++) {
    start[i] = total;
    total += Math.max(1, faces[i][3]);
  }
  const face = new Uint8Array(faces.length);
  const byVertex = new Map<number, number[]>();
  const byEdge = new Map<number, number[]>();
  const key = (a: number, b: number): number => Math.min(a, b) * 65536 + Math.max(a, b);
  faces.forEach((f, i) => {
    const k = f[3];
    if (k === 0) return;
    face[i] = smoothAll || zones.has(parts[f[0]][1]) ? 1 : 0;
    for (let j = 0; j < k; j++) {
      const v = f[4 + j];
      (byVertex.get(v) ?? byVertex.set(v, []).get(v)!).push(i);
      const e = key(v, f[4 + ((j + 1) % k)]);
      (byEdge.get(e) ?? byEdge.set(e, []).get(e)!).push(i);
    }
  });
  const n = new Float32Array(3 * total);
  const nb = new Int32Array(total).fill(-1);
  const sharp = new Uint8Array(total);
  const nrm = (i: number): number[] => [normals[3 * faces[i][2]], normals[3 * faces[i][2] + 1], normals[3 * faces[i][2] + 2]];
  faces.forEach((f, i) => {
    const k = f[3];
    if (k === 0 || !face[i]) return;
    const own = nrm(i);
    for (let j = 0; j < k; j++) {
      const at = start[i] + j;
      let sx = 0, sy = 0, sz = 0;
      for (const g of byVertex.get(f[4 + j]) ?? []) {
        if (faces[g][0] !== f[0] && parts[faces[g][0]][1] !== parts[f[0]][1]) continue;
        const gn = nrm(g);
        if (gn[0] * own[0] + gn[1] * own[1] + gn[2] * own[2] >= cosCrease) { sx += gn[0]; sy += gn[1]; sz += gn[2]; }
      }
      let l = Math.hypot(sx, sy, sz);
      if (l === 0) { sx = own[0]; sy = own[1]; sz = own[2]; l = 1; }
      n[3 * at] = sx / l; n[3 * at + 1] = sy / l; n[3 * at + 2] = sz / l;
      const others = (byEdge.get(key(f[4 + j], f[4 + ((j + 1) % k)])) ?? []).filter((g) => g !== i && faces[g][3] > 0);
      if (others.length) {
        nb[at] = others[0];
        const gn = nrm(others[0]);
        sharp[at] = gn[0] * own[0] + gn[1] * own[1] + gn[2] * own[2] < cosLine ? 1 : 0;
      } // an edge with no face across it is not drawn: loft seams and part ends are open edges, not creases
    }
  });
  return { face, start, n, nb, crease: sharp };
}

/** Parses and checks a .mud3d document. Throws an Error with a readable message. */
export function parseModel(source: string | object): Model {
  let d: any = typeof source === 'string' ? JSON.parse(source) : source;
  if (!d || (d.mud3d !== 1 && d.mud3d !== 2)) throw new Error('not a .mud3d version 1 file');
  // a version 2 model may have no faces at all when it has a section that draws
  const v2 = d.mud3d === 2;
  const section = v2 && d.globe != null;
  if (v2 && d.f == null && !section && ['vortex', 'field', 'sprite'].some((k) => d[k] != null)) {
    throw new Error(`mud3d: this ${d.kind ?? 'model'} is drawn by the engine (see the model_render tool); this viewer draws faces and globes`);
  }
  if (section && d.f == null) d = { ...d, v: [], n: [], bsp: [], f: [], parts: [] };
  if (!ints(d.v) || !ints(d.n) || !ints(d.bsp) || !Array.isArray(d.f) || !Array.isArray(d.parts)) throw new Error('mud3d: missing v, n, f, bsp or parts');
  const q = Number(d.q) || 20;
  const verts = Float64Array.from(d.v as number[], (n) => n / q);
  const normals = Float64Array.from(d.n as number[], (n) => n / 1000);
  const slotNames = Object.keys(d.slots ?? {});
  for (const s of slotNames) if (!isRamp(d.slots[s])) throw new Error(`mud3d: slot ${s} needs hex colours`);
  const palettes: Record<string, Palette> = {};
  for (const [id, pal] of Object.entries<any>(d.palettes ?? {})) {
    const out: Palette = {};
    for (const [k, v] of Object.entries<any>(pal)) if (isRamp(v) || isColour(v)) out[k] = v as Ramp | string;
    palettes[id] = out;
  }
  const glows: [number, string][] = (d.glows ?? []).map((g: any) => {
    if (!Number.isFinite(g?.[0]) || !isColour(g?.[1])) throw new Error('mud3d: bad glow');
    return [g[0], g[1]];
  });
  const nv = verts.length / 3;
  const nn = normals.length / 3;
  const faces = d.f as number[][];
  for (const f of faces) {
    if (!ints(f) || f.length < 4) throw new Error('mud3d: bad face');
    const [part, slot, n, k] = f;
    if (part < 0 || part >= d.parts.length || n < 0 || n >= nn) throw new Error('mud3d: face out of range');
    if (k === 0) {
      if (slot >= glows.length || !(f[4] >= 0 && f[4] < nv)) throw new Error('mud3d: bad glow face');
    } else {
      if (f.length !== 4 + 2 * k || slot >= slotNames.length) throw new Error('mud3d: bad face length or slot');
      for (let i = 0; i < k; i++) if (!(f[4 + i] >= 0 && f[4 + i] < nv) || f[4 + k + i] > nn || f[4 + k + i] < -(nn + 9)) throw new Error('mud3d: index out of range');
    }
  }
  // unpack the preorder BSP
  const t = d.bsp as number[];
  const count = t.length / 2;
  const nodeStart = new Int32Array(count);
  const nodeCount = new Int32Array(count);
  const nodePlane = new Int32Array(count).fill(-1);
  const nodeFront = new Int32Array(count).fill(-1);
  const nodeBack = new Int32Array(count).fill(-1);
  const pending: [number, Int32Array][] = [];
  let face = 0;
  for (let i = 0; i < count; i++) {
    if (i > 0) {
      const slot = pending.pop();
      if (!slot) throw new Error('mud3d: bad bsp');
      slot[1][slot[0]] = i;
    }
    const items = t[2 * i];
    nodeStart[i] = face;
    nodeCount[i] = Math.max(0, items);
    face += nodeCount[i];
    if (items < 0) {
      // a plane that carries no face of its own
      if (-items - 1 >= nn) throw new Error('mud3d: bad bsp plane');
      nodePlane[i] = -items - 1;
    } else if (t[2 * i + 1] && faces[nodeStart[i]]?.[3] > 0) {
      nodePlane[i] = faces[nodeStart[i]][2];
    }
    if (t[2 * i + 1] & 2) pending.push([i, nodeBack]);
    if (t[2 * i + 1] & 1) pending.push([i, nodeFront]);
  }
  if (face !== faces.length || pending.length) throw new Error('mud3d: bsp does not match the faces');
  let mx = 0;
  let my = 0;
  let mz = 0;
  for (let i = 0; i < nv; i++) {
    mx = Math.max(mx, Math.abs(verts[3 * i]));
    my = Math.max(my, Math.abs(verts[3 * i + 1]));
    mz = Math.max(mz, Math.abs(verts[3 * i + 2]));
  }
  const slotsList = Object.keys(d.slots ?? {});
  const globe = section ? parseGlobe(d.globe, slotsList) : undefined;
  const radius = Number(d.radius) || Math.max(Math.hypot(mx, my, mz), globe ? globeExtent(globe) : 0) || 1;
  let extent = 0;
  for (let axis = 0; axis < 3; axis++) {
    let lo = Infinity;
    let hi = -Infinity;
    for (let i = 0; i < nv; i++) {
      lo = Math.min(lo, verts[3 * i + axis]);
      hi = Math.max(hi, verts[3 * i + axis]);
    }
    extent = Math.max(extent, hi - lo);
  }
  const sizeM = Number(d.size_m) > 0 ? Number(d.size_m) : 0;
  const parts = (d.parts as any[]).map((p) => [String(p[0]), String(p[1])] as [string, string]);
  return {
    name: String(d.name ?? 'model'),
    title: String(d.title ?? d.name ?? 'model'),
    faction: d.faction ?? null,
    view: pair(d.view, [35, 28]),
    artView: pair(d.art_view, [90, 90]),
    radius,
    // long flat ships may use a wide frame's width; round or tall things must fit its height
    aspect: nv === 0 ? 1 : Math.min(mx, my) > 0.75 * radius || mz > 0.5 * radius ? 1 : Math.min(1.5, Math.max(1, radius / Math.max(Math.min(mx, my), mz * 1.3, 1))),
    slotNames,
    slots: d.slots,
    palettes,
    parts,
    zones: [...new Set(parts.map((p) => p[1]))].sort(),
    glows,
    halo: d.halo && isColour(d.halo[1]) ? [Number(d.halo[0]), d.halo[1]] : undefined,
    kind: v2 && typeof d.kind === 'string' ? d.kind : 'solid',
    globe,
    smooth: v2 && d.shading != null && faces.length ? buildSmooth(faces, parts, normals, d.shading) : undefined,
    lineWidth: Number(d.line_width) || 0.8,
    sizeM,
    unitM: extent > 0 ? sizeM / extent : 0,
    verts,
    normals,
    faces,
    nodeStart,
    nodeCount,
    nodePlane,
    nodeFront,
    nodeBack,
  };
}

/** Camera axes in ship space (x forward, y starboard, z up): screen right, screen up, towards the viewer. */
export function camera(az: number, el: number): { r: number[]; u: number[]; d: number[]; } {
  const a = (az * Math.PI) / 180;
  const e = (el * Math.PI) / 180;
  const ca = Math.cos(a);
  const sa = Math.sin(a);
  const ce = Math.cos(e);
  const se = Math.sin(e);
  return { r: [sa, -ca, 0], u: [-se * ca, -se * sa, ce], d: [ce * ca, ce * sa, se] };
}

export function fitScale(m: Model, width: number, height: number, zoom = 1): number {
  return (0.48 * Math.min(width, height * m.aspect) * zoom) / m.radius;
}

/** Face indices in back-to-front order for a view direction (before back-face culling). */
export function drawOrder(m: Model, d: number[]): number[] {
  const out: number[] = [];
  const N = m.normals;
  // stack entries: node >= 0 to visit, or ~node meaning "emit this node's faces"
  const stack: number[] = [0];
  while (stack.length) {
    let i = stack.pop() as number;
    if (i < 0) {
      i = ~i;
      for (let k = 0; k < m.nodeCount[i]; k++) out.push(m.nodeStart[i] + k);
      continue;
    }
    const n = m.nodePlane[i] * 3;
    const toward = n < 0 || N[n] * d[0] + N[n + 1] * d[1] + N[n + 2] * d[2] > 0;
    const far = toward ? m.nodeBack[i] : m.nodeFront[i];
    const near = toward ? m.nodeFront[i] : m.nodeBack[i];
    if (near >= 0) stack.push(near);
    stack.push(~i);
    if (far >= 0) stack.push(far);
  }
  return out;
}

const hex = (c: string): number[] => [parseInt(c.slice(1, 3), 16), parseInt(c.slice(3, 5), 16), parseInt(c.slice(5, 7), 16)];
const mix = (a: number[], b: number[], t: number): number[] => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];
const toHex = (c: number[]): string => '#' + c.map((v) => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, '0')).join('');
const DAMAGE: number[][] = [hex('#ffa080'), hex('#e8382a'), hex('#741010')];
const r1 = (n: number): number => Math.round(n * 10) / 10;

/** One view as a back-to-front display list, in pixels. SVG export and the canvas both paint from this. */
export type Item =
  | { kind: 'run'; slot: number; level: number; hurt: boolean; polys: number[]; } // polys: k, x, y ... repeated
  | { kind: 'lines'; rim: string; width: number; alpha: number; hurt: boolean; segs: number[]; } // x1, y1, x2, y2 ...
  | { kind: 'glow'; x: number; y: number; r: number; colour: string; alpha: number; };

export interface Scene {
  items: Item[];
  outline: Map<string, number[]>; // rim colour -> silhouette segments, painted first at double width
  ghost: number[]; // damaged faces, shown through the ship
  zones: Map<string, number[]>; // zone -> polygons, when asked for
  faces: number; // front faces actually drawn
  s: number;
  cx: number;
  cy: number;
  lineWidth: number;
  seam: number;
  reach: number; // half length of the shading sweep
  stops: (slot: number, level: number, hurt: boolean) => string[];
  globe?: { r: number; colour: string; width: number; };
}

/** Draws a face of a smooth zone: each triangle of it is cut into smaller ones while it is wider than about 12 pixels, each shaded from the
 * normal at its middle (the corner normals interpolated and made unit again), and the triangles of one shade are one run. The pieces of
 * one face do not overlap, so they may be grouped; the canvas strokes each run in its own colour, which hides the seams. */
function emitSmooth(items: Item[], f: number[], sm: Smooth, base: number, X: Float64Array, Y: Float64Array, L: number[], ll: number, motion: boolean, hurt: boolean): void {
  const k = f[3];
  const step = motion ? 4 : 2;
  const maxDepth = motion ? 1 : 2;
  const bins = new Map<number, number[]>();
  const leaf = (x0: number, y0: number, x1: number, y1: number, x2: number, y2: number, nx: number, ny: number, nz: number): void => {
    const l = Math.hypot(nx, ny, nz) || 1;
    const lit = (nx * L[0] + ny * L[1] + nz * L[2]) / (l * ll);
    const level = Math.round(((lit - 0.66) * 0.8 * 48) / step) * step;
    let list = bins.get(level);
    if (!list) bins.set(level, (list = []));
    list.push(3, x0, y0, x1, y1, x2, y2);
  };
  const cut = (x0: number, y0: number, a0: number[], x1: number, y1: number, a1: number[], x2: number, y2: number, a2: number[], depth: number): void => {
    const longest = Math.max(Math.hypot(x1 - x0, y1 - y0), Math.hypot(x2 - x1, y2 - y1), Math.hypot(x0 - x2, y0 - y2));
    if (depth >= maxDepth || longest <= 12) {
      leaf(x0, y0, x1, y1, x2, y2, a0[0] + a1[0] + a2[0], a0[1] + a1[1] + a2[1], a0[2] + a1[2] + a2[2]);
      return;
    }
    const mid = (p: number[], q: number[]): number[] => {
      const v = [p[0] + q[0], p[1] + q[1], p[2] + q[2]];
      const l = Math.hypot(v[0], v[1], v[2]) || 1;
      return [v[0] / l, v[1] / l, v[2] / l];
    };
    const m01 = mid(a0, a1), m12 = mid(a1, a2), m20 = mid(a2, a0);
    const x01 = (x0 + x1) / 2, y01 = (y0 + y1) / 2, x12 = (x1 + x2) / 2, y12 = (y1 + y2) / 2, x20 = (x2 + x0) / 2, y20 = (y2 + y0) / 2;
    cut(x0, y0, a0, x01, y01, m01, x20, y20, m20, depth + 1);
    cut(x01, y01, m01, x1, y1, a1, x12, y12, m12, depth + 1);
    cut(x20, y20, m20, x12, y12, m12, x2, y2, a2, depth + 1);
    cut(x01, y01, m01, x12, y12, m12, x20, y20, m20, depth + 1);
  };
  const corner = (i: number): number[] => [sm.n[3 * (base + i)], sm.n[3 * (base + i) + 1], sm.n[3 * (base + i) + 2]];
  for (let i = 1; i + 1 < k; i++) {
    const a = f[4], b = f[4 + i], c = f[4 + i + 1];
    cut(X[a], Y[a], corner(0), X[b], Y[b], corner(i), X[c], Y[c], corner(i + 1), 0);
  }
  for (const [level, polys] of bins) items.push({ kind: 'run', slot: f[1], level, hurt, polys });
}

export function scene(m: Model, o: RenderOptions): Scene {
  const { r, u, d } = camera(o.az, o.el);
  const s = o.scale ?? fitScale(m, o.width, o.height, o.zoom ?? 1);
  const [cx, cy] = o.center ?? [o.width / 2, o.height / 2];
  const V = m.verts;
  const nv = V.length / 3;
  const X = new Float64Array(nv);
  const Y = new Float64Array(nv);
  for (let i = 0; i < nv; i++) {
    const x = V[3 * i];
    const y = V[3 * i + 1];
    const z = V[3 * i + 2];
    X[i] = r1(cx + s * (r[0] * x + r[1] * y + r[2] * z));
    Y[i] = r1(cy - s * (u[0] * x + u[1] * y + u[2] * z));
  }
  const pal: Palette = (o.faction && m.palettes[o.faction]) || {};
  const ramps = m.slotNames.map((name) => {
    const ramp = (isRamp(pal[name]) ? pal[name] : m.slots[name]) as Ramp;
    return { c: [hex(ramp[0]), hex(ramp[1]), hex(ramp[2])], rim: ramp[3] ?? ramp[0] };
  });
  const glowColour = (c: string): string => {
    if (!c.startsWith('@')) return c;
    const own = (m.faction && m.palettes[m.faction]) || {};
    const v = pal[c.slice(1)] ?? own[c.slice(1)];
    return typeof v === 'string' ? v : '#9fd8ff';
  };
  // light fixed to the viewer: from the upper left, like the sprite art
  const L = [0, 1, 2].map((i) => -0.42 * r[i] + 0.6 * u[i] + 0.68 * d[i]);
  const ll = Math.hypot(L[0], L[1], L[2]);
  const N = m.normals;
  const damaged = new Set(o.damage ?? []);
  const lines = o.lines !== false;
  const motion = o.motion === true;
  const lw = Math.max(0.55, Math.min(3, m.lineWidth * s));
  const items: Item[] = [];
  const outline = new Map<string, number[]>();
  const ghost: number[] = [];
  const zones = new Map<string, number[]>();
  let run: Extract<Item, { kind: 'run'; }> | null = null;
  let drawn = 0;

  for (const fi of drawOrder(m, d)) {
    const f = m.faces[fi];
    const n = f[2] * 3;
    const nd = N[n] * d[0] + N[n + 1] * d[1] + N[n + 2] * d[2];
    const k = f[3];
    const zone = m.parts[f[0]][1];
    if (k === 0) {
      if (o.glow === false) continue;
      const [gr, gc] = m.glows[f[1]];
      const alpha = Math.max(0, Math.min(1, 0.55 + 0.75 * nd));
      if (alpha <= 0.02 || (motion && gr * s < 3)) continue;
      items.push({ kind: 'glow', x: X[f[4]], y: Y[f[4]], r: r1(gr * s), colour: damaged.has(zone) ? '#ff2a1a' : glowColour(gc), alpha: Math.round(alpha * 100) / 100 });
      run = null;
      continue;
    }
    if (nd <= 0.0005) continue;
    drawn++;
    const lit = (N[n] * L[0] + N[n + 1] * L[1] + N[n + 2] * L[2]) / ll;
    // while turning, fewer shades mean longer runs of one colour
    const step = motion ? 4 : 1;
    const level = m.halo ? 0 : Math.round(((lit - 0.66) * 0.8 * 48) / step) * step;
    const hurt = damaged.has(zone);
    const sm = m.smooth && m.smooth.face[fi] ? m.smooth : null;
    if (sm) {
      emitSmooth(items, f, sm, sm.start[fi], X, Y, L, ll, motion, hurt);
      run = null;
    } else {
      // faces of one colour that follow each other share a run; a face with edge lines ends it
      if (!run || run.slot !== f[1] || run.level !== level || run.hurt !== hurt) {
        run = { kind: 'run', slot: f[1], level, hurt, polys: [] };
        items.push(run);
      }
      run.polys.push(k);
      for (let i = 0; i < k; i++) run.polys.push(X[f[4 + i]], Y[f[4 + i]]);
    }
    const keep = (list: number[]): void => {
      list.push(k);
      for (let i = 0; i < k; i++) list.push(X[f[4 + i]], Y[f[4 + i]]);
    };
    if (hurt && zone !== 'hull' && o.xray !== false) keep(ghost);
    if (o.overlays) {
      let list = zones.get(zone);
      if (!list) zones.set(zone, (list = []));
      keep(list);
    }
    if (!lines) continue;
    let hard: number[] | null = null;
    let crease: number[] | null = null;
    let panel: number[] | null = null;
    for (let i = 0; i < k; i++) {
      const code = f[4 + k + i];
      const a = f[4 + i];
      const b = f[4 + ((i + 1) % k)];
      if (sm) {
        // a rounded surface: the silhouette (from the stored edge codes), and edges sharper than CREASE_LINE between two faces that show, once
        let silhouette = false;
        if (code > 0 || code <= -10) {
          const c = (code > 0 ? code - 1 : -code - 10) * 3;
          silhouette = N[c] * d[0] + N[c + 1] * d[1] + N[c + 2] * d[2] <= 0.0005;
        }
        if (silhouette) { (hard ??= []).push(X[a], Y[a], X[b], Y[b]); continue; }
        const at = sm.start[fi] + i;
        const g = sm.nb[at];
        if (sm.crease[at] && (g >= 0 && (fi < g && N[m.faces[g][2] * 3] * d[0] + N[m.faces[g][2] * 3 + 1] * d[1] + N[m.faces[g][2] * 3 + 2] * d[2] > 0.0005))) (crease ??= []).push(X[a], Y[a], X[b], Y[b]);
        continue;
      }
      if (code === 0) continue;
      let silhouette = false;
      if (code > 0 || code <= -10) {
        const c = (code > 0 ? code - 1 : -code - 10) * 3;
        silhouette = N[c] * d[0] + N[c + 1] * d[1] + N[c + 2] * d[2] <= 0.0005;
      }
      if (silhouette) (hard ??= []).push(X[a], Y[a], X[b], Y[b]);
      else if (code === -2) (panel ??= []).push(X[a], Y[a], X[b], Y[b]);
      else if (code < 0) (crease ??= []).push(X[a], Y[a], X[b], Y[b]);
    }
    if (!hard && !crease && !panel) continue;
    const rim = hurt ? '#ffc8b8' : ramps[f[1]].rim;
    if (hard) {
      let list = outline.get(rim);
      if (!list) outline.set(rim, (list = []));
      for (const v of hard) list.push(v);
    }
    if (motion) continue; // while turning only the outer outline is kept
    if (hard) items.push({ kind: 'lines', rim, width: r1(lw), alpha: 1, hurt, segs: hard });
    if (crease) items.push({ kind: 'lines', rim, width: r1(lw * 0.7), alpha: 0.72, hurt, segs: crease });
    if (panel) items.push({ kind: 'lines', rim, width: r1(lw * 0.6), alpha: 0.45, hurt, segs: panel });
    run = null;
  }

  const stops = (slot: number, level: number, hurt: boolean): string[] => {
    const c = ramps[slot].c;
    const out: string[] = [];
    for (let i = 0; i <= 4; i++) {
      const t = m.halo ? 0.5 : Math.max(0, Math.min(1, 0.5 + level / 48 + (2 - i) * 0.2));
      let rgb = t >= 0.5 ? mix(c[1], c[0], (t - 0.5) * 2) : mix(c[2], c[1], t * 2);
      if (hurt) rgb = mix(rgb, t >= 0.5 ? mix(DAMAGE[1], DAMAGE[0], (t - 0.5) * 2) : mix(DAMAGE[2], DAMAGE[1], t * 2), 0.82);
      out.push(toHex(rgb));
    }
    return out;
  };
  return {
    items,
    outline,
    ghost,
    zones,
    faces: drawn,
    s,
    cx,
    cy,
    lineWidth: lw,
    seam: r1(Math.max(0.5, Math.min(1, 0.22 * s))),
    reach: m.radius * s,
    stops,
    globe: m.halo ? { r: r1(m.halo[0] * s), colour: m.halo[1], width: r1(2.2 * s) } : undefined,
  };
}

// the globe wash: flat surface colours, then one smooth light-and-terminator pass, as the sprite art does it
const WASH: [number, string, number][] = [[0, '#ffffff', 0.34], [0.38, '#ffffff', 0], [0.62, '#000000', 0.12], [1, '#000000', 0.78]];
const GHOST = '#ff3a28';

const polyPath = (p: number[]): string => {
  let d = '';
  for (let i = 0; i < p.length;) {
    const k = p[i++];
    for (let j = 0; j < k; j++, i += 2) d += (j ? 'L' : 'M') + p[i] + ' ' + p[i + 1];
    d += 'Z';
  }
  return d;
};
const segPath = (p: number[]): string => {
  let d = '';
  for (let i = 0; i < p.length; i += 4) d += `M${p[i]} ${p[i + 1]}L${p[i + 2]} ${p[i + 3]}`;
  return d;
};

export interface Rendered {
  defs: string;
  body: string;
  faces: number; // front faces actually drawn
  elements: number;
  zonePaths: Map<string, string>; // zone -> path data of its visible faces
}

export function renderBody(m: Model, o: RenderOptions): Rendered {
  const sc = scene(m, o);
  const prefix = o.idPrefix ?? 'm3';
  const grads = new Map<string, string>();
  const { cx, cy, reach } = sc;
  const out: string[] = [];
  for (const [rim, segs] of sc.outline) out.push(`<path d="${segPath(segs)}" fill="none" stroke="${rim}" stroke-width="${r1(sc.lineWidth * 1.7)}" stroke-linecap="round"/>`);
  for (const it of sc.items) {
    if (it.kind === 'run') {
      // one gradient per (colour slot, light level): the art's diagonal sweep from the upper left
      const id = `${prefix}-s${it.slot}${it.hurt ? 'd' : '_'}${it.level + 99}`;
      if (!grads.has(id)) {
        const stops = sc.stops(it.slot, it.level, it.hurt).map((c, i) => `<stop offset="${i / 4}" stop-color="${c}"/>`).join('');
        grads.set(id, `<linearGradient id="${id}" gradientUnits="userSpaceOnUse" x1="${r1(cx - reach * 0.7)}" y1="${r1(cy - reach * 0.7)}" x2="${r1(cx + reach * 0.7)}" y2="${r1(cy + reach * 0.7)}">${stops}</linearGradient>`);
      }
      out.push(`<path${it.hurt ? ' class="dmg"' : ''} d="${polyPath(it.polys)}" fill="url(#${id})" stroke="url(#${id})" stroke-width="${sc.seam}"/>`);
    } else if (it.kind === 'lines') {
      out.push(`<path${it.hurt ? ' class="dmg"' : ''} d="${segPath(it.segs)}" fill="none" stroke="${it.rim}" stroke-width="${it.width}" stroke-linecap="round"${it.alpha < 1 ? ` stroke-opacity="${it.alpha}"` : ''}/>`);
    } else {
      const id = `${prefix}-g${it.colour.slice(1)}`;
      grads.set(id, `<radialGradient id="${id}"><stop offset="0" stop-color="#fff" stop-opacity="1"/><stop offset=".28" stop-color="${it.colour}" stop-opacity=".95"/><stop offset="1" stop-color="${it.colour}" stop-opacity="0"/></radialGradient>`);
      out.push(`<circle cx="${it.x}" cy="${it.y}" r="${it.r}" fill="url(#${id})" opacity="${it.alpha}"/>`);
    }
  }
  if (sc.ghost.length) out.push(`<path class="dmg" d="${polyPath(sc.ghost)}" fill="${GHOST}" fill-opacity=".3"/>`);
  if (sc.globe) {
    const id = `${prefix}-globe`;
    const stops = WASH.map(([at, c, a]) => `<stop offset="${at}" stop-color="${c}" stop-opacity="${a}"/>`).join('');
    grads.set(id, `<radialGradient id="${id}" cx=".34" cy=".3" r=".8">${stops}</radialGradient>`);
    out.push(`<circle cx="${cx}" cy="${cy}" r="${sc.globe.r}" fill="url(#${id})"/>`);
    out.push(`<circle cx="${cx}" cy="${cy}" r="${sc.globe.r}" fill="none" stroke="${sc.globe.colour}" stroke-width="${sc.globe.width}" stroke-opacity=".9"/>`);
  }
  const zonePaths = new Map<string, string>();
  for (const [zone, polys] of sc.zones) zonePaths.set(zone, polyPath(polys));
  return { defs: [...grads.values()].join(''), body: out.join(''), faces: sc.faces, elements: out.length, zonePaths };
}

// ---------------------------------------------------------------- canvas
export type Ctx = CanvasRenderingContext2D;

const tracePolys = (g: Ctx, p: number[]): void => {
  for (let i = 0; i < p.length;) {
    const k = p[i++];
    g.moveTo(p[i], p[i + 1]);
    i += 2;
    for (let j = 1; j < k; j++, i += 2) g.lineTo(p[i], p[i + 1]);
    g.closePath();
  }
};
const traceSegs = (g: Ctx, p: number[]): void => {
  for (let i = 0; i < p.length; i += 4) {
    g.moveTo(p[i], p[i + 1]);
    g.lineTo(p[i + 2], p[i + 3]);
  }
};

// a glow is painted once per colour, then stamped: far cheaper than a gradient each time
const sprites = new Map<string, HTMLCanvasElement>();
function glowSprite(colour: string): HTMLCanvasElement {
  let c = sprites.get(colour);
  if (c) return c;
  c = document.createElement('canvas');
  c.width = c.height = 128;
  const g = c.getContext('2d') as Ctx;
  const grad = g.createRadialGradient(64, 64, 0, 64, 64, 64);
  const [red, green, blue] = hex(colour);
  grad.addColorStop(0, '#ffffff');
  grad.addColorStop(0.28, `rgba(${red},${green},${blue},0.95)`);
  grad.addColorStop(1, `rgba(${red},${green},${blue},0)`);
  g.fillStyle = grad;
  g.fillRect(0, 0, 128, 128);
  sprites.set(colour, c);
  return c;
}

/** Paints a scene on a canvas whose transform already maps the scene's pixels. */
export function paintScene(g: Ctx, sc: Scene): void {
  const { cx, cy, reach } = sc;
  const grads = new Map<number, CanvasGradient>();
  g.lineJoin = 'round';
  g.lineCap = 'round';
  g.globalAlpha = 1;
  for (const [rim, segs] of sc.outline) {
    g.beginPath();
    traceSegs(g, segs);
    g.strokeStyle = rim;
    g.lineWidth = sc.lineWidth * 1.7;
    g.stroke();
  }
  for (const it of sc.items) {
    if (it.kind === 'run') {
      const key = it.slot * 1000 + it.level + (it.hurt ? 500 : 100);
      let grad = grads.get(key);
      if (!grad) {
        grad = g.createLinearGradient(cx - reach * 0.7, cy - reach * 0.7, cx + reach * 0.7, cy + reach * 0.7);
        const stops = sc.stops(it.slot, it.level, it.hurt);
        for (let i = 0; i < stops.length; i++) grad.addColorStop(i / 4, stops[i]);
        grads.set(key, grad);
      }
      g.beginPath();
      tracePolys(g, it.polys);
      g.fillStyle = grad;
      g.fill();
      g.strokeStyle = grad;
      g.lineWidth = sc.seam;
      g.stroke();
    } else if (it.kind === 'lines') {
      g.beginPath();
      traceSegs(g, it.segs);
      g.strokeStyle = it.rim;
      g.lineWidth = it.width;
      g.globalAlpha = it.alpha;
      g.stroke();
      g.globalAlpha = 1;
    } else {
      g.globalAlpha = it.alpha;
      g.drawImage(glowSprite(it.colour), it.x - it.r, it.y - it.r, it.r * 2, it.r * 2);
      g.globalAlpha = 1;
    }
  }
  if (sc.globe) {
    const r = sc.globe.r;
    // the same circle gradient as the SVG's: centre and radius as fractions of the globe's box
    const x = cx - r + 0.68 * r;
    const y = cy - r + 0.6 * r;
    const wash = g.createRadialGradient(x, y, 0, x, y, 1.6 * r);
    for (const [at, c, a] of WASH) {
      const [red, green, blue] = hex(c);
      wash.addColorStop(at, `rgba(${red},${green},${blue},${a})`);
    }
    g.beginPath();
    g.arc(cx, cy, r, 0, Math.PI * 2);
    g.fillStyle = wash;
    g.fill();
    g.strokeStyle = sc.globe.colour;
    g.lineWidth = sc.globe.width;
    g.globalAlpha = 0.9;
    g.stroke();
    g.globalAlpha = 1;
  }
}

/** The see-through highlight of damaged zones: painted on its own layer so it can pulse without redrawing. */
export function paintGhost(g: Ctx, sc: Scene): void {
  if (!sc.ghost.length) return;
  g.beginPath();
  tracePolys(g, sc.ghost);
  g.globalAlpha = 0.35;
  g.fillStyle = GHOST;
  g.fill();
  g.globalAlpha = 1;
}

export const metres = (v: number): string => (v >= 1000 ? `${Math.round(v / 10) / 100} km` : `${Math.round(v)} m`);

/** The scale bar of the lower left corner, true for the view's pixels. Null if the model has no size. */
export function barGeometry(m: Model, o: RenderOptions): { x: number; y: number; w: number; label: string; } | null {
  if (!m.unitM) return null;
  const perMetre = (o.scale ?? fitScale(m, o.width, o.height, o.zoom ?? 1)) / m.unitM;
  let length = 1;
  for (const step of [2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000, 1e4, 2e4, 5e4, 1e5, 1e6, 1e7, 1e8]) {
    if (step * perMetre <= o.width * 0.22) length = step;
  }
  return { x: 40, y: o.height - 40, w: r1(length * perMetre), label: `${metres(length)}  (this is ${metres(m.sizeM)} across)` };
}

export function scaleBar(m: Model, o: RenderOptions): string {
  const b = barGeometry(m, o);
  if (!b) return '';
  const { x, y, w } = b;
  return `<g font-family="Menlo, monospace" font-size="11" fill="#c9d4e4"><path d="M${x} ${y - 5}V${y + 5}M${x} ${y}H${r1(x + w)}M${r1(x + w)} ${y - 5}V${y + 5}" stroke="#c9d4e4" stroke-width="1.5" fill="none"/><text x="${x}" y="${y - 10}">${b.label}</text></g>`;
}

/** Where a second model goes to be seen at its true size beside the first (lower right), or null. */
export function besideGeometry(m: Model, ref: Model, o: RenderOptions): { options: RenderOptions; x: number; y: number; label: string; } | null {
  if (!m.unitM || !ref.unitM || ref.sizeM > m.sizeM * 0.8) return null;
  const scale = ((o.scale ?? fitScale(m, o.width, o.height, o.zoom ?? 1)) * ref.unitM) / m.unitM;
  const half = ref.radius * scale;
  const cx = r1(o.width - Math.max(70, half + 24));
  const cy = r1(o.height - Math.max(68, half * 0.6 + 56));
  return {
    options: { az: o.az, el: o.el, width: o.width, height: o.height, scale, center: [cx, cy], lines: half > 60, glow: o.glow, motion: o.motion, idPrefix: `${o.idPrefix ?? 'm3'}-ref` },
    x: cx,
    y: o.height - 34,
    label: `${ref.name.replace(/[^\w .-]/g, '_')}, ${metres(ref.sizeM)}`,
  };
}

export function toScale(m: Model, ref: Model, o: RenderOptions): { defs: string; body: string; } {
  const b = besideGeometry(m, ref, o);
  if (!b) return { defs: '', body: '' };
  const r = renderBody(ref, b.options);
  const label = `<text x="${b.x}" y="${b.y}" text-anchor="middle" font-family="Menlo, monospace" font-size="11" fill="#c9d4e4">${b.label}</text>`;
  return { defs: r.defs, body: r.body + label };
}

/** The viewscreen backdrop: stars that slide with the heading, and the frame's inner edge. */
export function starfield(width: number, height: number, az: number, el: number): { stars: [number, number, number, string, number][]; inner: string; } {
  let seed = 20261207;
  const rnd = (): number => {
    seed = (seed * 48271) % 2147483647;
    return seed / 2147483647;
  };
  const stars: [number, number, number, string, number][] = [];
  for (let i = 0; i < 170; i++) {
    const depth = 0.35 + rnd() * 0.65;
    const x = (((rnd() * width + az * depth * (width / 120)) % width) + width) % width;
    const y = (((rnd() * height + el * depth * (height / 120)) % height) + height) % height;
    const big = rnd();
    stars.push([r1(x), r1(y), big > 0.97 ? 1.7 : r1(0.4 + depth * 0.6), big > 0.9 ? '#ffe8c0' : big < 0.15 ? '#b8d4ff' : '#ffffff', r1(0.25 + depth * 0.65)]);
  }
  const pad = Math.max(6, Math.round(Math.min(width, height) * 0.025));
  const inner = `M${pad * 3} ${pad}H${width - pad * 3}Q${width - pad} ${pad} ${width - pad} ${pad * 3}V${height - pad * 3}Q${width - pad} ${height - pad} ${width - pad * 3} ${height - pad}H${pad * 3}Q${pad} ${height - pad} ${pad} ${height - pad * 3}V${pad * 3}Q${pad} ${pad} ${pad * 3} ${pad}Z`;
  return { stars, inner };
}

export function viewscreen(width: number, height: number, az: number, el: number, prefix = 'm3'): { under: string; over: string; defs: string; } {
  const sky = starfield(width, height, az, el);
  const p = `${prefix}-vs`;
  const defs = `<radialGradient id="${p}bg" cx=".5" cy=".45" r=".75"><stop offset="0" stop-color="#0d1830"/><stop offset=".6" stop-color="#050a18"/><stop offset="1" stop-color="#010207"/></radialGradient>`;
  const under = `<rect width="${width}" height="${height}" fill="url(#${p}bg)"/>${sky.stars.map(([x, y, r, c, a]) => `<circle cx="${x}" cy="${y}" r="${r}" fill="${c}" opacity="${a}"/>`).join('')}`;
  const over = `<path d="M0 0H${width}V${height}H0Z${sky.inner}" fill="#1b2231" fill-rule="evenodd"/><path d="${sky.inner}" fill="none" stroke="#c98a2a" stroke-width="2" opacity=".85"/>`;
  return { under, over, defs };
}

/** A complete, standalone SVG document of one view: usable as ordinary art. */
export function toSVG(m: Model, o: RenderOptions): string {
  const body = renderBody(m, o);
  let under = '';
  let over = '';
  let defs = body.defs;
  if (o.background === 'viewscreen') {
    const v = viewscreen(o.width, o.height, o.az, o.el, o.idPrefix);
    under = v.under;
    over = v.over;
    defs += v.defs;
  } else if (o.background && o.background !== 'none') {
    under = `<rect width="${o.width}" height="${o.height}" fill="${o.background}"/>`;
  }
  const word = (t: string): string => t.replace(/[^\w.-]/g, '_');
  let zones = '';
  for (const zone of [...body.zonePaths.keys()].sort()) {
    zones += `<g id="${word(m.name)}.z.${word(zone)}" opacity="0"><path d="${body.zonePaths.get(zone)}" fill="#ff3030" data-zone="${word(zone)}"/></g>`;
  }
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${o.width} ${o.height}" width="${o.width}" height="${o.height}">${defs ? `<defs>${defs}</defs>` : ''}${under}<g stroke-linejoin="round">${body.body}</g>${zones}${over}</svg>`;
}

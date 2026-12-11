// Draws a compiled drawing (.mudart, gmcpkg-std docs/14-compiled-art.md) the way a client does. The preview draws
// art with this, never from the SVG, so what it shows is what ships.
//
// `frame` follows the rules of cairn's reader (cairn-lua src/mudart.lua and docs/mudart.md) and is tested against
// the same vectors (cairn-lua/tests/vectors/mudart); `renderArt` puts a frame into one SVG for the window, as a
// client that draws full SVG. internal/artc/assemble.go is the same at rest.

export interface MudLayer {
  id: string | null;
  box: number[];
  visible?: boolean;
  dynamic?: boolean;
  tags?: string[];
  svg?: string;
  basic?: string;
  png?: string;
  // where the picture goes, when it reaches beyond the box
  png_box?: number[];
  slots?: Record<string, string | number | boolean>;
  origin?: number[];
  transform?: number[];
  parent?: string;
  repeat?: boolean;
  clip?: number[] | { path: string };
  mask?: string;
  filter?: string;
  hit?: { path: string };
}

export interface MudAnimation {
  id: string; target: string; slot: string; keys: [number, unknown][]; repeat?: boolean; ease?: string;
  // when it starts: with the drawing, on a click of its target, or (default) when a script says
  start?: 'script' | 'load' | 'click';
}

export interface MudArt {
  format: number;
  source: string;
  viewBox: number[];
  defs?: string;
  layers: MudLayer[];
  fonts?: { family: string; file: string }[];
  states?: Record<string, Record<string, Record<string, unknown>>>;
  animations?: MudAnimation[];
}

type Values = Record<string, unknown>;
// What a script has set, by part name or "tag:<name>".
export type PartValues = Record<string, Values>;
export interface ArtRow { key?: string; value?: unknown; clickable?: boolean; self?: Values; parts?: { ref?: string; attrs?: Values }[] }
export interface ArtState {
  parts?: PartValues;
  rows?: Record<string, ArtRow[]>;
  // the parts that can be clicked
  hits?: Record<string, { value?: unknown; name?: string }>;
  // the states that are on, in the order they were set
  states?: string[];
  // running animations; without `at`, the last key
  animations?: { id: string; at?: number; stop?: boolean }[];
  draws?: 'full' | 'simple' | 'pictures';
}
export interface ArtHit {
  ref: string; key: unknown; x: number; y: number; w: number; h: number;
  value?: unknown; name?: string; rows?: string; path?: string; transform?: string;
  // the animations a click here starts
  play?: string[];
}
export interface FrameLayer { key: string; x: number; y: number; w: number; h: number; svg?: string; png?: string }
export interface Frame { viewBox: number[]; layers: FrameLayer[]; hits: ArtHit[]; boxes: Record<string, number[]>; skipped?: string[] }

const slotName = (k: string) => /^[A-Za-z][A-Za-z0-9_.-]*$/.test(k);
const MAX_ROWS = 200;

// numbers as %.14g
const text = (v: unknown): string => (typeof v === 'number' ? String(Number(v.toPrecision(14))) : v === undefined || v === null ? '' : String(v));
const esc = (v: unknown) => text(v)
  // eslint-disable-next-line no-control-regex
  .replace(/[\x00-\x08\x0b\x0c\x0e-\x1f]/g, '')
  .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
const number = (v: unknown, def: number) => {
  const n = typeof v === 'number' ? v : typeof v === 'string' && v.trim() !== '' ? Number(v) : NaN;
  return Number.isFinite(n) && Math.abs(n) <= 1e9 ? n : def;
};
const round = (v: number) => Math.floor(v * 10000 + 0.5) / 10000 || 0;

type M = number[];
const IDENTITY: M = [1, 0, 0, 1, 0, 0];
const mul = (m: M, n: M): M => [
  m[0] * n[0] + m[2] * n[1], m[1] * n[0] + m[3] * n[1],
  m[0] * n[2] + m[2] * n[3], m[1] * n[2] + m[3] * n[3],
  m[0] * n[4] + m[2] * n[5] + m[4], m[1] * n[4] + m[3] * n[5] + m[5],
];
const invert = (m: M): M => {
  const d = m[0] * m[3] - m[1] * m[2];
  if (d === 0) return IDENTITY;
  return [m[3] / d, -m[1] / d, -m[2] / d, m[0] / d, (m[2] * m[5] - m[3] * m[4]) / d, (m[1] * m[4] - m[0] * m[5]) / d];
};

// ---- animations ----

const colour = (v: unknown): number[] | null => {
  const m = typeof v === 'string' ? /^#([0-9a-fA-F]+)$/.exec(v) : null;
  let h = m?.[1] ?? '';
  if (h.length === 3 || h.length === 4) h = h.replace(/./g, '$&$&');
  if (h.length === 6) h += 'ff';
  return h.length === 8 ? [0, 2, 4, 6].map((i) => parseInt(h.slice(i, i + 2), 16)) : null;
};

const between = (a: unknown, b: unknown, f: number): unknown => {
  if (typeof a === 'number' && typeof b === 'number') return round(a + (b - a) * f);
  const x = colour(a);
  const y = colour(b);
  if (!x || !y) return a;
  const c = x.map((v, i) => Math.max(0, Math.min(255, Math.floor(v + (y[i] - v) * f + 0.5))));
  const hex = (n: number) => n.toString(16).padStart(2, '0');
  return `#${(c[3] === 255 ? c.slice(0, 3) : c).map(hex).join('')}`;
};

// sample is the value an animation gives its slot `ms` after it started (the last key without `ms`).
export function sample(a: MudAnimation, ms?: number): unknown {
  const last = a.keys[a.keys.length - 1];
  if (ms === undefined) return last[1];
  if (a.repeat && last[0] > 0) ms %= last[0];
  if (ms >= last[0]) return last[1];
  for (let i = a.keys.length - 2; i >= 0; i--) {
    const [t0, v0] = a.keys[i];
    const [t1, v1] = a.keys[i + 1];
    if (ms >= t0) return between(v0, v1, t1 > t0 ? (ms - t0) / (t1 - t0) : 1);
  }
  return a.keys[0][1];
}

// ---- layers ----

export function partLayers(art: MudArt): Map<string, MudLayer> {
  const out = new Map<string, MudLayer>();
  for (const l of art.layers) if (l.id && !out.has(l.id)) out.set(l.id, l);
  return out;
}

// The layer and the parts around it, outermost first.
function chainOf(l: MudLayer, byID: Map<string, MudLayer>): MudLayer[] {
  const out = [l];
  for (let p = l.parent ? byID.get(l.parent) : undefined; p && out.length <= 16; p = p.parent ? byID.get(p.parent) : undefined) out.unshift(p);
  return out;
}

interface Context { parts: PartValues; states: PartValues[]; animated: PartValues }

// A layer's values now: its slots, what was set, what a row set, the states, the running animations. In each,
// what names a tag of the layer comes before what names the layer.
function valuesOf(l: MudLayer, ctx: Context, extra?: PartValues): { values: Values; set: Set<string> } {
  const values: Values = { ...l.slots };
  const set = new Set<string>();
  const apply = (changes?: PartValues) => {
    if (!changes) return;
    for (const target of [...(l.tags ?? []).map((t) => `tag:${t}`), ...(l.id ? [l.id] : [])]) {
      for (const [k, v] of Object.entries(changes[target] ?? {})) if (slotName(k)) { values[k] = v; set.add(k); }
    }
  };
  apply(ctx.parts);
  apply(extra);
  ctx.states.forEach(apply);
  apply(ctx.animated);
  return { values, set };
}

// picture is where a layer's PNG goes
interface Placed { transform: string; opacity: number; box: number[]; picture: number[] }

// Whether a layer shows, its transforms, its opacity, and where its box has moved to.
function placed(chain: MudLayer[], ctx: Context, extra?: PartValues): Placed | null {
  const transforms: string[] = [];
  let opacity = 1;
  let now = IDENTITY;
  let authored = IDENTITY;
  for (const l of chain) {
    const v = valuesOf(l, ctx, extra).values;
    const shown = v.visible ?? l.visible !== false;
    if (shown === false || shown === 'false' || shown === 0) return null;
    opacity *= Math.max(0, Math.min(1, number(v.opacity, 1)));
    if (l.transform) {
      transforms.push(`matrix(${l.transform.map(text).join(' ')})`);
      now = mul(now, l.transform);
      authored = mul(authored, l.transform);
    }
    const x = number(v.x, 0);
    const y = number(v.y, 0);
    if (x !== 0 || y !== 0) {
      transforms.push(`translate(${text(x)} ${text(y)})`);
      now = mul(now, [1, 0, 0, 1, x, y]);
    }
    const turn = number(v.rotate, 0);
    const kx = number(v.skewX, 0);
    const ky = number(v.skewY, 0);
    const scale = number(v.scale, 1);
    const sx = scale * number(v.scaleX, 1);
    const sy = scale * number(v.scaleY, 1);
    if (turn !== 0 || kx !== 0 || ky !== 0 || sx !== 1 || sy !== 1) {
      let o = l.origin;
      if (!o) {
        const back = invert(authored);
        const cx = l.box[0] + l.box[2] / 2;
        const cy = l.box[1] + l.box[3] / 2;
        o = [back[0] * cx + back[2] * cy + back[4], back[1] * cx + back[3] * cy + back[5]];
      }
      const about = [`translate(${text(o[0])} ${text(o[1])})`];
      now = mul(now, [1, 0, 0, 1, o[0], o[1]]);
      if (turn !== 0) {
        about.push(`rotate(${text(turn)})`);
        const r = (turn * Math.PI) / 180;
        now = mul(now, [Math.cos(r), Math.sin(r), -Math.sin(r), Math.cos(r), 0, 0]);
      }
      if (kx !== 0) {
        about.push(`skewX(${text(kx)})`);
        now = mul(now, [1, 0, Math.tan((kx * Math.PI) / 180), 1, 0, 0]);
      }
      if (ky !== 0) {
        about.push(`skewY(${text(ky)})`);
        now = mul(now, [1, Math.tan((ky * Math.PI) / 180), 0, 1, 0, 0]);
      }
      if (sx !== 1 || sy !== 1) {
        about.push(sx === sy ? `scale(${text(sx)})` : `scale(${text(sx)} ${text(sy)})`);
        now = mul(now, [sx, 0, 0, sy, 0, 0]);
      }
      about.push(`translate(${text(-o[0])} ${text(-o[1])})`);
      now = mul(now, [1, 0, 0, 1, -o[0], -o[1]]);
      transforms.push(about.join(' '));
    }
  }
  // the authored box, moved by the difference between the transforms now and as authored
  const d = mul(now, invert(authored));
  const moved = ([bx, by, bw, bh]: number[]) => {
    const corners = [[bx, by], [bx + bw, by], [bx, by + bh], [bx + bw, by + bh]];
    const xs = corners.map(([x, y]) => d[0] * x + d[2] * y + d[4]);
    const ys = corners.map(([x, y]) => d[1] * x + d[3] * y + d[5]);
    const x1 = Math.min(...xs);
    const y1 = Math.min(...ys);
    return [round(x1), round(y1), round(Math.max(...xs) - x1), round(Math.max(...ys) - y1)];
  };
  const last = chain[chain.length - 1];
  return { transform: transforms.join(' '), opacity, box: moved(last.box), picture: moved(last.png_box ?? last.box) };
}

// A mask or a filter: markup (which gets an id if it has none) or a reference into defs.
function effect(value: string, name: string): { ref: string; markup: string } {
  if (!/^\s*</.test(value)) {
    return { ref: value.startsWith('url(') ? value : `url(#${value.replace(/^#/, '')})`, markup: '' };
  }
  let id = /^\s*<[^>]*?\sid\s*=\s*["']([^"']+)/.exec(value)?.[1];
  if (!id) {
    id = name;
    value = value.replace(/^(\s*<[\w:]+)/, `$1 id="${id}"`);
  }
  return { ref: `url(#${id})`, markup: value };
}

interface Drawn { body: string; defs: string; clip?: string; png?: string }

// What to show for one layer: its markup with the values in place, the definitions it adds, and its clip path.
// Null when there is nothing the host can show. `unique` keeps ids apart when layers share a document.
function compose(l: MudLayer, ctx: Context, extra: PartValues | undefined, where: Placed, draws: string, skipped: Set<string>, unique: string): Drawn | null {
  let source: string | undefined = l.svg;
  if (draws === 'pictures') {
    source = undefined;
    if (!l.png) { skipped.add('drawing'); return null; }
  } else if (draws === 'simple') {
    source = l.basic ?? (l.png ? undefined : l.svg);
  }
  if (source === undefined) return l.png ? { body: '', defs: '', png: l.png } : null;
  const { values, set } = valuesOf(l, ctx, extra);
  const used = new Set<string>();
  const fill = (markup: string) => markup.replace(/\{\{([A-Za-z][A-Za-z0-9_.-]*)\}\}/g, (_, name: string) => { used.add(name); return esc(values[name]); });
  let body = fill(source);
  let defs = '';
  let clip: string | undefined;
  const path = l.clip && !Array.isArray(l.clip) ? l.clip.path : undefined;
  if (draws === 'full') {
    for (const [attr, value] of [['mask', l.mask], ['filter', l.filter]] as const) {
      if (!value) continue;
      const e = effect(value, `mudart-${attr}${unique}`);
      body = `<g ${attr}="${esc(e.ref)}">${body}</g>`;
      defs += fill(e.markup);
    }
    if (path) {
      clip = `mudart-clip${unique}`;
      defs += `<clipPath id="${clip}"><path d="${esc(path)}"/></clipPath>`;
    }
  } else if (!l.basic) {
    if (l.mask) skipped.add('mask');
    if (l.filter) skipped.add('filter');
    if (path) skipped.add('clip path');
  }
  let attrs = '';
  if (where.transform) attrs += ` transform="${where.transform}"`;
  if (where.opacity < 1) attrs += ` opacity="${text(round(where.opacity))}"`;
  // a colour set on a part with no placeholder for it is inherited by what states none of its own
  for (const name of ['fill', 'stroke']) if (set.has(name) && !used.has(name)) attrs += ` ${name}="${esc(values[name])}"`;
  if (attrs && body) body = `<g${attrs}>${body}</g>`;
  // the clip is in drawing units, so it goes outside what moves the part
  if (clip && body) body = `<g clip-path="url(#${clip})">${body}</g>`;
  return { body, defs, clip };
}

interface Item { layer: MudLayer; where: Placed; drawn: Drawn | null; key: string; row?: string }

function walk(art: MudArt, state: ArtState, separate: boolean): { items: Item[]; hits: ArtHit[]; boxes: Record<string, number[]>; skipped: Set<string> } {
  const draws = state.draws ?? 'full';
  const rows = state.rows ?? {};
  const hits = state.hits ?? {};
  const ctx: Context = { parts: state.parts ?? {}, states: [], animated: {} };
  for (const name of state.states ?? []) if (art.states?.[name]) ctx.states.push(art.states[name]);
  // animations that start with the drawing run unless a script stopped them
  const runs: { id: string; at?: number; stop?: boolean }[] = [...(state.animations ?? [])];
  for (const a of art.animations ?? []) if (a.start === 'load' && !runs.some((r) => r.id === a.id)) runs.unshift({ id: a.id });
  for (const run of runs) {
    if (run.stop) continue;
    const a = art.animations?.find((x) => x.id === run.id);
    if (a) ctx.animated[a.target] = { ...ctx.animated[a.target], [a.slot]: sample(a, run.at) };
  }
  const byID = partLayers(art);
  const chains = art.layers.map((l) => chainOf(l, byID));
  const templates = chains.map((c) => c.find((l) => l.repeat));
  const out = { items: [] as Item[], hits: [] as ArtHit[], boxes: {} as Record<string, number[]>, skipped: new Set<string>() };
  const addHit = (layer: MudLayer, ref: string, key: unknown, where: Placed, more: Partial<ArtHit>) => {
    const [x, y, w, h] = where.box;
    const hit: ArtHit = { ref, key, x, y, w, h };
    for (const [k, v] of Object.entries(more)) if (v !== undefined) (hit as unknown as Values)[k] = v;
    if (layer.hit) {
      if (draws === 'full') {
        hit.path = layer.hit.path;
        if (where.transform) hit.transform = where.transform;
      } else out.skipped.add('hit path');
    }
    out.hits.push(hit);
  };
  const draw = (i: number, extra?: PartValues, row?: ArtRow & { key: string }, template?: MudLayer) => {
    const layer = art.layers[i];
    const where = placed(chains[i], ctx, extra);
    if (!where) return;
    const suffix = row ? `@${text(row.key)}` : '';
    // ids a layer adds are kept apart in the window's single document, and stay the same from draw to draw
    const drawn = compose(layer, ctx, extra, where, draws, out.skipped, separate ? '' : `-${i}${suffix.replace(/[^A-Za-z0-9_-]/g, '_')}`);
    out.items.push({ layer, where, drawn, key: (layer.id ?? `#${i + 1}`) + suffix, row: row?.key });
    if (layer.id && !row) out.boxes[layer.id] = where.box;
    let h = layer.id ? hits[layer.id] : undefined;
    let ref = layer.id ?? '';
    for (const t of layer.tags ?? []) if (!h && hits[`tag:${t}`]) { h = hits[`tag:${t}`]; ref = `tag:${t}`; }
    // an animation that starts on a click makes its target clickable, whether or not anything else listens
    const starts = (art.animations ?? []).filter((a) => a.start === 'click'
      && ((layer.id && a.target === layer.id) || (layer.tags ?? []).some((t) => a.target === `tag:${t}`))).map((a) => a.id);
    const play = starts.length ? starts : undefined;
    if (row && layer === template) {
      if (row.clickable) addHit(layer, template!.id!, row.key, where, { value: row.value, rows: template!.id!, name: h?.name, play });
    } else if (h || play) {
      if (!h && !ref) ref = starts[0];
      addHit(layer, ref, row ? row.key : h?.value ?? layer.id ?? ref, where, { name: h?.name, rows: row ? template!.id! : undefined, play });
    }
  };
  art.layers.forEach((layer, i) => {
    const template = templates[i];
    if (!template) { draw(i); return; }
    if (layer !== template) return;
    // the template and what is inside it, once for each row
    (rows[template.id ?? ''] ?? []).slice(0, MAX_ROWS).forEach((row, n) => {
      const extra: PartValues = { [template.id!]: row.self ?? {} };
      for (const p of row.parts ?? []) if (p.ref) extra[p.ref] = { ...extra[p.ref], ...p.attrs };
      const r = { key: row.key ?? String(n), value: row.value, clickable: row.clickable };
      art.layers.forEach((_, j) => { if (templates[j] === template) draw(j, extra, r, template); });
    });
  });
  return out;
}

// frame is what to draw now: whole SVG documents or pictures, each with its rectangle, and the click areas.
export function frame(art: MudArt, state: ArtState = {}): Frame {
  const { items, hits, boxes, skipped } = walk(art, state, true);
  const layers: FrameLayer[] = [];
  for (const { layer, where, drawn, key } of items) {
    if (!drawn) continue;
    if (drawn.png) {
      const [x, y, w, h] = where.picture;
      layers.push({ key, x, y, w, h, png: drawn.png });
      continue;
    }
    const [x, y, w, h] = Array.isArray(layer.clip) ? layer.clip : art.viewBox;
    const view = [x, y, w, h].map(text).join(' ');
    layers.push({ key, x, y, w, h, svg: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="${view}">${art.defs ?? ''}${drawn.defs}${drawn.body}</svg>` });
  }
  return { viewBox: [...art.viewBox], layers, hits, boxes, ...(skipped.size ? { skipped: [...skipped].sort() } : {}) };
}

// renderArt is the frame as one SVG. A named layer is <g data-part="name">, inside a repeated row with
// data-row="key".
export function renderArt(art: MudArt, state: ArtState = {}): { svg: string; hits: ArtHit[] } {
  const { items, hits } = walk(art, state, false);
  let out = '';
  for (const { layer, where, drawn, row, key } of items) {
    if (!drawn) continue;
    let one = drawn.body;
    if (drawn.png) {
      const [x, y, w, h] = where.picture;
      one = `<image href="${esc(drawn.png)}" x="${x}" y="${y}" width="${w}" height="${h}"/>`;
    } else if (one) {
      if (Array.isArray(layer.clip)) {
        const [x, y, w, h] = layer.clip;
        one = `<svg x="${x}" y="${y}" width="${w}" height="${h}" viewBox="${x} ${y} ${w} ${h}">${one}</svg>`;
      }
      one = drawn.defs + one;
    }
    if (!one) continue;
    // every layer has a group of its own, so that one can be redrawn without the others
    const name = layer.id ?? layer.parent;
    out += `<g data-item="${esc(key)}"${name ? ` data-part="${esc(name)}"` : ''}${row !== undefined ? ` data-row="${esc(row)}"` : ''}>${one}</g>`;
  }
  // the preview is given a package's fonts as data
  const fonts = (art.fonts ?? []).filter((f) => f.file.startsWith('data:'))
    // registered at normal weight, as the client's drawing renderer does (new FontFace): bold is then faked at the
    // normal width. Left to itself a variable font takes its true bold, wider, and words run out of their drawing.
    .map((f) => `@font-face{font-family:"${esc(f.family)}";font-weight:normal;src:url(${f.file})}`).join('');
  const [x, y, w, h] = art.viewBox;
  return { svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${x} ${y} ${w} ${h}">${fonts ? `<style>${fonts}</style>` : ''}${art.defs ?? ''}${out}</svg>`, hits };
}

// hitRect is the transparent click area of a hit: its shape where it has one, else its box.
export function hitRect(h: ArtHit): string {
  if (h.path) {
    return `<path data-hit="${esc(h.ref)}" d="${esc(h.path)}"${h.transform ? ` transform="${h.transform}"` : ''} fill="transparent"/>`;
  }
  return `<rect data-hit="${esc(h.ref)}" x="${h.x}" y="${h.y}" width="${h.w}" height="${h.h}" fill="transparent"/>`;
}

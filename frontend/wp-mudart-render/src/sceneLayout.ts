// The pure parts of the 3D viewscreen's drawing (sceneView.ts): easing between two engine placements, and where the
// labels go. No placement or attitude maths: the engine decides where things are (waypointmu ui/mud3d, SCENE.md).

/** One placed contact or marker, in the pixels of the canvas (nodeScene.ts makes them from the engine's scene). */
export interface ScenePart {
  key: string; x: number; y: number; px: number; depth: number; marker: boolean; target: boolean; label?: string;
  scope?: string; model?: string; body?: string; palette?: string; damage?: string[];
  viewAz: number; viewEl: number; roll: number; error?: string;
}
export interface SceneFrame { fovH: number; parts: ScenePart[] }

const turn = (a: number, b: number, t: number): number => a + ((((b - a) % 360) + 540) % 360 - 180) * t;
const mix = (a: number, b: number, t: number): number => a + (b - a) * t;

/** The parts t of the way (0..1) from one frame to the next, matched by key. New parts appear where they are, and
 * parts that left are gone: no state is invented. */
export function tween(from: ScenePart[], to: ScenePart[], t: number): ScenePart[] {
  const old = new Map(from.map((p) => [p.key, p]));
  const k = Math.max(0, Math.min(1, t));
  return to.map((p) => {
    const o = old.get(p.key);
    if (!o || o.marker !== p.marker) return p;
    return {
      ...p, x: mix(o.x, p.x, k), y: mix(o.y, p.y, k), px: mix(o.px, p.px, k),
      viewAz: turn(o.viewAz, p.viewAz, k), viewEl: mix(o.viewEl, p.viewEl, k), roll: turn(o.roll, p.roll, k),
    };
  });
}

export interface Box { x: number; y: number; w: number; h: number }
export interface Label { key: string; text: string; box: Box; ax: number; ay: number; leader: boolean }

const overlaps = (a: Box, b: Box): boolean => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

/** Places each label near its part without covering another label or a bracket: under it first, then above, then in
 * further slots, with a leader line when it had to move. A label with no free slot is left out, nearest parts first to
 * be placed. */
export function placeLabels(parts: ScenePart[], size: (p: ScenePart) => number, measure: (s: string) => number,
  W: number, H: number, line: number, blocked: Box[] = []): Label[] {
  const used: Box[] = [...blocked];
  const out: Label[] = [];
  const order = [...parts].filter((p) => p.label).sort((a, b) => Number(b.target) - Number(a.target) || a.depth - b.depth);
  for (const p of order) {
    const w = measure(p.label!) + 8, h = line, half = size(p) / 2;
    for (let i = 0; i < 12; i++) {
      const below = i % 2 === 0;
      const step = Math.floor(i / 2) * (line + 2);
      const y = below ? p.y + half + 4 + step : p.y - half - 4 - h - step;
      const shift = i >= 6 ? (below ? w / 2 : -w / 2) : 0;
      const box = { x: Math.max(2, Math.min(W - w - 2, p.x - w / 2 + shift)), y, w, h };
      if (box.y < 2 || box.y + h > H - 2 || used.some((u) => overlaps(u, box))) continue;
      used.push(box);
      out.push({ key: p.key, text: p.label!, box, ax: p.x, ay: below ? p.y + half : p.y - half, leader: i > 1 });
      break;
    }
  }
  return out;
}

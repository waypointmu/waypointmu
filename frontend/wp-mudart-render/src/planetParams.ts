// The planet viewer's settings: what a picture of a body depends on besides its recipe (the same in WebGL and Go), and the
// recipe's own parameters as the Parameters panel edits them.

export interface PlanetSettings {
  az: number;            // heading: the turn about the pole, degrees
  el: number;            // elevation: the pole tipped toward the viewer, degrees
  zoom: number;
  lightAz: number;       // the light, degrees from the viewer (negative is left), and above the horizon
  lightEl: number;
  spin: boolean;         // turn by itself
  spinSpeed: number;     // degrees a second
  bg: 'starfield' | 'black' | 'grey';
  scale: number;         // resolution scale of the picture
  aa: boolean;           // draw at twice the size and shrink (WebGL), 2x2 samples (Go)
  cloudOpacity: number;
  lightsGain: number;
  off: string[];         // layers off: atmo, rings, clouds, lights, albedo, height, glow
  exportSize: number;
}

export const DEFAULT_SETTINGS: PlanetSettings = {
  az: 0, el: 0, zoom: 1, lightAz: -36, lightEl: 20, spin: true, spinSpeed: 14, bg: 'starfield', scale: 1, aa: true,
  cloudOpacity: 1, lightsGain: 1, off: [], exportSize: 2048,
};

export const LIGHT_PRESETS: [string, number, number][] = [['Full', 0, 0], ['Left', -60, 15], ['Right', 60, 15], ['Top', 0, 70], ['Crescent', 130, 10], ['Night', 175, 0]];
export const VIEW_PRESETS: [string, number, number][] = [['Face', 0, 0], ['Tipped', 0, 30], ['Pole', 0, 85], ['Turned', 120, 15]];

const KEY = 'planet-view:';
export function loadSettings(root: string, path: string): PlanetSettings {
  try {
    const raw = localStorage.getItem(KEY + root + '\u0000' + path);
    if (raw) return { ...DEFAULT_SETTINGS, ...JSON.parse(raw) };
  } catch { /* use the defaults */ }
  return { ...DEFAULT_SETTINGS };
}
export function saveSettings(root: string, path: string, s: PlanetSettings): void {
  try { localStorage.setItem(KEY + root + '\u0000' + path, JSON.stringify(s)); } catch { /* not kept */ }
}

/** The vector toward the light in view axes (x right, y up, z away from the viewer) for an angle from the viewer and a height. */
export function lightVector(az: number, el: number): [number, number, number] {
  const a = (az * Math.PI) / 180, e = (el * Math.PI) / 180;
  return [Math.sin(a) * Math.cos(e), Math.sin(e), -Math.cos(a) * Math.cos(e)];
}

/** What the engine's renderer is told (PlanetViewReq in app_planet_live.go); the layers it handles itself are off here. */
export function goRequest(s: PlanetSettings, w: number, h: number, time: number) {
  const l = lightVector(s.lightAz, s.lightEl);
  return {
    W: w, H: h, Zoom: s.zoom, AA: s.aa, Spin: (s.az * Math.PI) / 180, Elev: s.el, Light: l, Time: time, Bg: s.bg,
    CloudOpacity: s.off.includes('clouds') ? 0 : s.cloudOpacity, LightsGain: s.off.includes('lights') ? 0 : s.lightsGain,
    Off: s.off,
  };
}

// ---------------------------------------------------------------- the recipe

export type Recipe = Record<string, unknown>;
export const bodyOf = (r: Recipe): { name: 'planet' | 'star'; o: Record<string, unknown> } | null => {
  if (r.planet && typeof r.planet === 'object') return { name: 'planet', o: r.planet as Record<string, unknown> };
  if (r.star && typeof r.star === 'object') return { name: 'star', o: r.star as Record<string, unknown> };
  return null;
};

export function getPath(r: unknown, key: string): unknown {
  let n: unknown = r;
  for (const p of key.split('.')) {
    if (n == null || typeof n !== 'object') return undefined;
    n = (n as Record<string, unknown>)[p];
  }
  return n;
}

/** A copy of the recipe with one member set (undefined removes it). */
export function setPath<T>(r: T, key: string, value: unknown): T {
  const parts = key.split('.');
  const go = (n: unknown, i: number): unknown => {
    const p = parts[i];
    const last = i === parts.length - 1;
    if (Array.isArray(n)) {
      const c = n.slice();
      const ix = Number(p);
      c[ix] = last ? value : go(c[ix], i + 1);
      return c;
    }
    const c: Record<string, unknown> = { ...((n && typeof n === 'object' ? n : {}) as Record<string, unknown>) };
    if (last) { if (value === undefined) delete c[p]; else c[p] = value; } else c[p] = go(c[p], i + 1);
    return c;
  };
  return go(r, 0) as T;
}

export interface NumP { key: string; label: string; min: number; max: number; step: number; def: number }
export interface ColP { key: string; label: string; def: string }
export interface Group {
  id: string; title: string; kind: 'planet' | 'star' | 'both';
  base: string;                       // the member of the body the group lives under ('' for the body itself)
  add?: unknown;                      // what adding the group puts there; without it the group is always there
  nums: NumP[]; cols: ColP[];
  stops?: 'land' | 'land2' | 'bands.colors' | 'rings.colors';
}

const n = (key: string, label: string, min: number, max: number, step: number, def: number): NumP => ({ key, label, min, max, step, def });
const c = (key: string, label: string, def: string): ColP => ({ key, label, def });

export const GROUPS: Group[] = [
  { id: 'body', title: 'Body', kind: 'both', base: '', nums: [n('tilt', 'Axial tilt (°)', -90, 90, 0.5, 0), n('seed', 'Seed', 0, 9999, 1, 1)], cols: [] },
  { id: 'terrain', title: 'Terrain', kind: 'planet', base: 'terrain', add: { freq: 2, oct: 6, sea: 0.4 },
    nums: [n('freq', 'Frequency', 0.3, 8, 0.05, 2), n('oct', 'Octaves', 1, 8, 1, 6), n('gain', 'Gain', 0.2, 0.8, 0.01, 0.5), n('ridge', 'Ridges', 0, 1, 0.01, 0), n('warp', 'Warp', 0, 2, 0.01, 0), n('sea', 'Sea level', -1, 1, 0.01, 0.4), n('relief', 'Relief', 0, 3, 0.05, 1), n('moist', 'Moisture', 0, 4, 0.05, 1)], cols: [] },
  { id: 'colours', title: 'Water and land colours', kind: 'planet', base: '', nums: [], cols: [c('water.0', 'Deep water', '#06224f'), c('water.1', 'Shallow water', '#2f7fc4')], stops: 'land' },
  { id: 'land2', title: 'Second land ramp', kind: 'planet', base: 'land2', add: [[0, '#5a4a3a'], [1, '#c8b090']], nums: [], cols: [], stops: 'land2' },
  { id: 'ice', title: 'Ice caps', kind: 'planet', base: 'ice', add: { lat: 0.8, soft: 0.1, noise: 0.3 }, nums: [n('lat', 'Latitude', 0, 1, 0.01, 0.8), n('soft', 'Softness', 0, 0.5, 0.01, 0.1), n('noise', 'Noise', 0, 1, 0.01, 0.3)], cols: [] },
  { id: 'clouds', title: 'Clouds', kind: 'planet', base: 'clouds', add: { cover: 0.4, freq: 2.4, oct: 5, shadow: 0.5 },
    nums: [n('cover', 'Cover', 0, 1, 0.01, 0.4), n('freq', 'Frequency', 0.3, 8, 0.05, 2.4), n('oct', 'Octaves', 1, 8, 1, 5), n('shadow', 'Shadow', 0, 1, 0.01, 0.5), n('speed', 'Drift', -0.05, 0.05, 0.001, 0.005), n('stretch', 'Stretch', 0.2, 8, 0.05, 1)], cols: [] },
  { id: 'atmo', title: 'Atmosphere', kind: 'planet', base: 'atmo', add: { color: '#79b2ff', thick: 0.08, scatter: 0.9, haze: 0.2 },
    nums: [n('thick', 'Thickness', 0, 0.5, 0.005, 0.08), n('scatter', 'Scatter', 0, 3, 0.05, 0.9), n('haze', 'Haze', 0, 1, 0.01, 0.2)], cols: [c('color', 'Colour', '#79b2ff')] },
  { id: 'lights', title: 'City lights', kind: 'planet', base: 'lights', add: { color: '#ffd48a', density: 0.4 }, nums: [n('density', 'Density', 0, 1, 0.01, 0.4)], cols: [c('color', 'Colour', '#ffd48a')] },
  { id: 'bands', title: 'Gas bands', kind: 'planet', base: 'bands', add: { n: 7, turb: 0.7, streak: 0.5, colors: [[0, '#5e4214'], [0.5, '#c4a040'], [1, '#e8d48c']] },
    nums: [n('n', 'Bands', 1, 24, 0.5, 7), n('turb', 'Turbulence', 0, 2, 0.01, 0.7), n('streak', 'Streaks', 0, 1, 0.01, 0.5)], cols: [], stops: 'bands.colors' },
  { id: 'storm', title: 'Storm spot', kind: 'planet', base: 'bands.storm', add: { lat: -20, lon: 70, rx: 25, ry: 9, swirl: 1.4, color: '#f3e6a8' },
    nums: [n('lat', 'Latitude', -90, 90, 1, -20), n('lon', 'Longitude', -180, 180, 1, 70), n('rx', 'Width (°)', 1, 60, 1, 25), n('ry', 'Height (°)', 1, 60, 1, 9), n('swirl', 'Swirl', 0, 4, 0.05, 1.4)], cols: [c('color', 'Colour', '#f3e6a8')] },
  { id: 'rings', title: 'Rings', kind: 'planet', base: 'rings', add: { in: 1.3, out: 2.2, shadow: 0.5, colors: [[0, '#8a7a60', 0], [0.3, '#c8b48a', 0.8], [0.7, '#a89270', 0.6], [1, '#8a7a60', 0.1]] },
    nums: [n('in', 'Inner radius', 1, 3, 0.01, 1.3), n('out', 'Outer radius', 1.1, 5, 0.01, 2.2), n('shadow', 'Shadow', 0, 1, 0.01, 0.5)], cols: [], stops: 'rings.colors' },
  { id: 'lava', title: 'Cracks and lava', kind: 'planet', base: 'lava', add: { crack: 0.2, glow: 1, freq: 2, crust: 0.8, color: '#ff4010' },
    nums: [n('crack', 'Crack width', 0.02, 0.6, 0.01, 0.2), n('glow', 'Glow', 0, 3, 0.05, 1), n('freq', 'Plate size', 0.5, 8, 0.05, 2), n('crust', 'Crust darkness', 0, 1, 0.01, 0.8)], cols: [c('color', 'Lava colour', '#ff4010')] },
  { id: 'craters', title: 'Craters', kind: 'planet', base: 'craters', add: { density: 0.7, size: 0.7, depth: 0.8, freq: 5, ejecta: 0.5 },
    nums: [n('density', 'Density', 0, 1, 0.01, 0.7), n('size', 'Largest size', 0.1, 1.5, 0.01, 0.7), n('depth', 'Depth', 0, 2, 0.01, 0.8), n('freq', 'Scale', 1, 12, 0.1, 5), n('ejecta', 'Ejecta', 0, 1, 0.01, 0.5)], cols: [] },
  { id: 'star', title: 'Star', kind: 'star', base: '', nums: [n('limb', 'Limb darkening', 0, 1, 0.01, 0.5), n('spots', 'Spots', 0, 1, 0.01, 0), n('beam', 'Beam', 0, 1, 0.01, 0), n('pulse', 'Pulse', 0, 2, 0.01, 0)], cols: [c('core', 'Core', '#fff4c0'), c('edge', 'Edge', '#ff9020'), c('corona_color', 'Corona colour', '#ffb060')] },
  { id: 'gran', title: 'Granulation', kind: 'star', base: 'gran', add: { freq: 12, amp: 0.4 }, nums: [n('freq', 'Frequency', 1, 60, 0.5, 12), n('amp', 'Amount', 0, 1, 0.01, 0.4)], cols: [] },
  { id: 'corona', title: 'Corona', kind: 'star', base: 'corona', add: { size: 1, k: 1 }, nums: [n('size', 'Size', 0, 3, 0.01, 1), n('k', 'Intensity', 0, 4, 0.05, 1)], cols: [] },
];

/** Does the recipe have this group (a group without `add` is always there)? */
export function hasGroup(body: Record<string, unknown>, g: Group): boolean {
  if (g.add === undefined) return true;
  return getPath(body, g.base) !== undefined;
}

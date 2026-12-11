// The cairn host override: the hook a host binds into cairn-lua and cairn-js so that, on a platform with a native
// ABI, a script's model calls are answered by this package (WebGL) and the Go engine instead of by cairn's own
// Lua or JavaScript drawing. SPEC.md section 8 says who owns what. This file is only the interface, the capability
// ladder and a stub; the cairn side (squat-95: cairn-lua/docs, cairn-js) and the host's binding are not here.
//
// The names `load`, `unload`, `configure` are the mud3d host ABI that exists today (cairn-lua docs/mud3d.md, "Host ABI").
// `render`, `layers` and `capabilities` are proposed; rename them here when the cairn model API settles.
import type { Scope } from './host';

/** Who draws: the host's own renderer (native, the Go engine), the web view's WebGL, or the script itself. */
export type Backend = 'host' | 'webgl' | 'script';
export type Level = 0 | 1 | 2 | 3;

export interface Capabilities {
  backend: Backend;
  /** the highest level of detail this backend draws (0 to 3) */
  maxLevel: Level;
  /** it can draw a recipe (.mud3de or the recipe in a .m3b) live; false means baked views only */
  recipe: boolean;
  /** it can give a model's zone layers for damage */
  zoneLayers: boolean;
}

/** The ladder: host/native 3; JavaScript with WebGL up to 3; pure Lua, or JavaScript without WebGL, 0 (baked views only). */
export function capabilitiesFor(env: { nativeAbi: boolean; webgl: boolean; javascript: boolean }): Capabilities {
  if (env.nativeAbi) return { backend: 'host', maxLevel: 3, recipe: true, zoneLayers: true };
  if (env.javascript && env.webgl) return { backend: 'webgl', maxLevel: 3, recipe: true, zoneLayers: true };
  return { backend: 'script', maxLevel: 0, recipe: false, zoneLayers: true };
}

export interface ModelInfo {
  id: string; hash: string; name: string; title: string; zones: string[]; palettes: string[];
  faces: number; vertices: number; view: { heading: number; elevation: number };
}

/** What a script asks for: this model, at this width, from this angle. */
export interface RenderRequest {
  /** the id from `load` */
  model: string;
  /** width on screen in pixels; chooses the level unless `level` is given */
  size: number;
  heading: number;
  elevation: number;
  palette?: string;
  /** zone names shown damaged or gone */
  damage?: string[];
  level?: Level;
}

export interface RenderedPicture {
  kind: 'png' | 'svg' | 'mudart';
  /** a data URL for png, SVG text for svg, the compiled art's JSON text for mudart */
  data: string;
  width: number;
  height: number;
  level: Level;
}

/** One zone's drawing, so a script can show it damaged or gone without drawing the whole ship again. */
export interface ZoneLayer { zone: string; svg: string }

export interface CairnModelHook {
  /** a path in the calling package, or the file's content (.mud3de, .m3b); gives back what cairn's `load` gives */
  load(source: string, scope?: Scope): Promise<ModelInfo>;
  unload(id: string): void;
  configure?(options: { limit?: number; budget?: number; interval?: number }): void;
  render(req: RenderRequest): Promise<RenderedPicture>;
  layers?(req: RenderRequest): Promise<ZoneLayer[]>;
  capabilities(): Capabilities;
}

/** A hook that draws nothing: it reports what it can do and refuses the rest, so a host can wire cairn up before the
 * real renderer exists. Everything it refuses says so, and a script falls back to its own drawing. */
export function stubCairnHook(caps: Capabilities = capabilitiesFor({ nativeAbi: false, webgl: false, javascript: false })): CairnModelHook {
  return {
    load: () => Promise.reject(new Error('mud3d: load is not implemented by this host yet')),
    unload: () => undefined,
    render: () => Promise.reject(new Error('mud3d: render is not implemented by this host yet')),
    layers: () => Promise.reject(new Error('mud3d: layers is not implemented by this host yet')),
    capabilities: () => caps,
  };
}

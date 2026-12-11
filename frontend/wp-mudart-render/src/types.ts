// The wire types of the render calls (the Go structs in the Studio's app_mud3de*.go, app_planet_live.go; the client's
// engine exports the same shapes). One source of truth for every app that draws with wp-mudart-render.
import type { BodyData } from './planetGL';

// A .mud3de model drawn by the engine's depth-buffer renderer (waypointmu ui/mud3d, gmcpkg mud3de).
export interface MudeArgs { az: number; el: number; w: number; h: number; lod: number; zoom?: number; palette?: string; damage?: string[]; outline?: 'light' | 'dark' | 'off'; aa?: boolean; flat?: boolean; creases?: boolean }
export interface MudeLevel { level: number; faces: number; triangles: number; vertices: number; tessMs: number }
export interface MudeInfo { path: string; bytes: number; name: string; title: string; faction: string; sizeM: number; heading: number; elevation: number; zones: string[]; palettes: string[]; levels: MudeLevel[]; parseMs: number }
/** the polygons of one level of a .mud3de model for the window's own renderer (lib/mud3deGL.ts) */
export interface MudeMeshResult {
  info: MudeInfo; lod: number; radius: number; smooth: boolean; faces: number; triangles: number; vertices: number;
  pos: string; cn: string; fn: string; ids: string; faceN: string; faceI: string; partZone: number[]; slots: string[];
  glows: { at: number[]; r: number; dir: number[]; zone: number; colour: string; rgb: number[] }[];
  parseMs: number; tessMs: number; exportMs: number; bytes: number;
}
/** the Go scene renderer of the Stage test (app_mud3de_scene.go) */
export interface StageOpenResult { session: string; models: string[]; skipped: string[]; palettes: number[]; sizesM: number[]; loadMs: number }
export interface StageFrameArgs {
  w: number; h: number; scale: number; aa: 0 | 1 | 2; outline: boolean; stars: boolean; impostors: boolean; workers: number; dt: number;
  frozen?: { heading: number; elevation: number; t: number } | null; format: 'jpeg' | 'png' | 'raw'; quality?: number;
}
export interface StageFrame {
  format: 'jpeg' | 'png' | 'raw'; data: string; w: number; h: number; bytes: number;
  clearMs: number; objectsMs: number; setupMs: number; rasterMs: number; outlineMs: number; aaMs: number; resolveMs: number;
  renderMs: number; stepMs: number; encodeMs: number; totalMs: number;
  instances: number; meshes: number; dots: number; impostors: number; culled: number; triangles: number; perLevel: number[]; workers: number;
}
export interface MudeTablesResult { tabs: string; rim: number[]; crease: number[]; glowRGB: number[][]; hurt: number[]; palette: string }
/** a planet or star as edited: its table, and its maps when they changed since the key the window held */
export type PlanetLive = BodyData & { key: string; same: boolean };
export interface PlanetViewReq { W: number; H: number; Zoom: number; AA: boolean; Spin: number; Elev: number; Light: number[]; Time: number; Bg: string; CloudOpacity: number; LightsGain: number; Off: string[] }
export interface MudeResult {
  png: string; info: MudeInfo; lod: number; w: number; h: number; aa: boolean; faces: number; triangles: number; drawn: number;
  parseMs: number; tessMs: number; setupMs: number; fillMs: number; outlineMs: number; resolveMs: number; rasterMs: number; encodeMs: number; totalMs: number; renderer: string;
}


// camera follow modes (waypointmu ui/mud3d camera.go); degrees, the game's frame: bearing 0 is +X, counter-clockwise
export type CameraMode = 'forward' | 'aft' | 'port' | 'starboard' | 'track' | 'follow' | 'free';
export interface CameraOwn { bearing: number; mark: number; roll: number }
/** a contact's absolute bearing and mark, and size_m (0 keeps the default framing) */
export interface CameraContact { bearing: number; mark: number; sizeM: number }
/** where the viewer looks; frameM is the half frame in metres, fov in degrees; 0 is the renderer's default */
export interface CameraView { bearing: number; mark: number; roll: number; frameM: number; fovH: number; fovV?: number /* for the picture's size, from the host */ }
/** ok is false for free, which keeps the user's own view */
export interface CameraAnswer { ok: boolean; view: CameraView }

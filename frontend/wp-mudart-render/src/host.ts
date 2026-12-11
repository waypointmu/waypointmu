// What an app gives wp-mudart-render so it can draw: the calls that need the app's Go engine. The package never
// reaches for a backend itself (no Wails, no fetch of its own), so the Studio and the client load the same code and
// differ only in the object they pass. Every method maps one to one to an engine call (see SPEC.md).
import type {
  CameraAnswer, CameraContact, CameraMode, CameraOwn,
  MudeArgs, MudeMeshResult, MudeResult, MudeTablesResult, PlanetLive, PlanetViewReq,
  StageFrame, StageFrameArgs, StageOpenResult,
} from './types';
import type { BodyData } from './planetGL';
import type { M3bReport } from './m3bTypes';

/** Bumped when a method is removed or changes its meaning. Adding an optional method does not bump it. */
export const RENDER_API_VERSION = 1;

/** `scope` names where a path is read from: the Studio's project root, or the client's package id. The package treats
 * it as opaque and hands it back. */
export type Scope = string;

export interface RenderHost {
  /** The RENDER_API_VERSION the host was written against. */
  readonly apiVersion: number;

  // .mud3de ships (gmcpkg mud3de; Studio app_mud3de_gl.go / app_mud3de_body.go / app_mud3de.go)
  /** the polygons of one level for the window's WebGL renderer: ModelMesh(root, path, lod) */
  ModelMesh(scope: Scope, path: string, lod: number): Promise<MudeMeshResult>;
  /** colour tables for a palette and outline: ModelTables(root, path, lod, palette, outline) */
  ModelTables(scope: Scope, path: string, lod: number, palette: string, outline: string): Promise<MudeTablesResult>;
  /** the table of a planet or star (kind planet / star): ModelBody(root, path) */
  ModelBody(scope: Scope, path: string): Promise<BodyData>;
  /** one picture by the Go depth-buffer renderer: RenderModel(root, path, args) */
  RenderModel(scope: Scope, path: string, args: MudeArgs): Promise<MudeResult>;

  // the Stage scene (Studio app_mud3de_scene.go; waypointmu ui/mud3d zscene*.go)
  StageOpen(scope: Scope, paths: string[], ships: number, rocks: number): Promise<StageOpenResult>;
  StageFleet(session: string, ships: number, rocks: number): Promise<void>;
  StageRender(session: string, args: StageFrameArgs): Promise<StageFrame>;
  StageClose(session: string): Promise<void>;

  // planets and stars, live (Studio app_planet_live.go)
  PlanetRecipe(scope: Scope, path: string): Promise<string>;
  PlanetKey(recipe: string, width: number, textures: Record<string, string>): Promise<string>;
  PlanetBake(scope: Scope, path: string, recipe: string, haveKey: string, width: number, textures: Record<string, string>): Promise<PlanetLive>;
  PlanetRenderGo(scope: Scope, path: string, recipe: string, textures: Record<string, string>, req: PlanetViewReq): Promise<MudeResult>;

  // camera follow modes (waypointmu ui/mud3d CameraFor and FromFeed; Studio app_camera.go). Optional: a host without
  // them has no follow modes (see camera.ts).
  CameraFor?(mode: CameraMode, own: CameraOwn, target: CameraContact): Promise<CameraAnswer>;
  CameraFromFeed?(viewBearing: number, viewMark: number, fov: number): Promise<CameraAnswer>;
  /** the vertical field of view that goes with a horizontal one on a width by height picture */
  VerticalFov?(horizDeg: number, width: number, height: number): Promise<number>;

  // magnification (waypointmu ui/mud3d magnify.go; Studio app_camera.go). Optional, as the camera calls. A "mud3d"
  // node's 3D view needs none of them: the engine applies them as it places it (nodeScene.ts).
  /** the horizontal field at a magnification (MagFov) */
  MagFov?(baseDeg: number, mag: number): Promise<number>;
  /** the magnification that makes a target about wantFraction of the width (AutoMag); steps null is the engine's list */
  AutoMag?(sizeM: number, distanceM: number, wantFraction: number, steps: number[] | null, current: number): Promise<number>;
  /** the width in pixels of a thing of this size at this distance (ApparentPx); null at a distance of 0 or less */
  ApparentPx?(pictureW: number, sizeM: number, distanceM: number, fovH: number): Promise<number | null>;

  // .m3b (gmcpkg m3b; Studio app_m3b.go). Optional: a host that cannot read .m3b leaves them out.
  M3bOpen?(path: string): Promise<M3bReport>;
  M3bViewSVG?(path: string, id: string): Promise<string>;
  M3bThumbnail?(path: string): Promise<string>;
  M3bLive?(path: string, az: number, el: number, width: number, palette: string, damage: string[]): Promise<string>;
}

/** Whether a host was written for this build of the package. Throws a clear error instead of a failed call later. */
export function checkHost(host: RenderHost): RenderHost {
  if (host.apiVersion !== RENDER_API_VERSION) {
    throw new Error(`wp-mudart-render API ${RENDER_API_VERSION} cannot be driven by a host written for ${host.apiVersion}`);
  }
  return host;
}

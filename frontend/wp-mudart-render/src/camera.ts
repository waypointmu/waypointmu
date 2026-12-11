// Camera follow modes on the web side. The maths of a mode (which way forward, port or track look) is the engine's,
// once, in Go (ui/mud3d camera.go) and is asked through the host. This file only moves smoothly from one answer to the
// next, lets a drag take over, and turns an answer into the numbers the two WebGL renderers take: the one place where
// that conversion is made.
import type { RenderHost } from './host';
import type { CameraAnswer, CameraContact, CameraMode, CameraOwn, CameraView } from './types';

const wrap360 = (d: number): number => ((d % 360) + 360) % 360;

/** from a to b degrees the short way round, at t 0..1 */
export const lerpAngle = (a: number, b: number, t: number): number => wrap360(a + (((b - a + 540) % 360) - 180) * t);

const ease = (t: number): number => t * t * (3 - 2 * t);
const lerp = (a: number, b: number, t: number): number => a + (b - a) * t;
// 0 means 'the renderer's default', which cannot be blended with a number
const blend = (a: number, b: number, t: number): number => (a > 0 && b > 0 ? lerp(a, b, t) : b);

export function mixViews(a: CameraView, b: CameraView, t: number): CameraView {
  return {
    bearing: lerpAngle(a.bearing, b.bearing, t), mark: lerp(a.mark, b.mark, t),
    roll: ((a.roll + (((b.roll - a.roll + 540) % 360) - 180) * t)), frameM: blend(a.frameM, b.frameM, t), fovH: blend(a.fovH, b.fovH, t),
    fovV: blend(a.fovV ?? 0, b.fovV ?? 0, t) || undefined,
  };
}

/** The camera of the single-model viewer (GLView az, el, zoom: orbiting a model of size_m `sizeM`, whose own heading
 * is `modelBearing`) for a view from the own ship towards it. A view says where the viewer looks (game frame: bearing
 * counter-clockwise, mark up), so the eye is on the other side: el = -mark. The model's frame has y to starboard, so
 * its azimuth runs the other way round from a bearing: az = modelBearing - bearing - 180. Roll is not drawn. */
export function toOrbitView(v: CameraView, sizeM: number, width: number, height: number, modelBearing = 0): { az: number; el: number; zoom: number } {
  // the viewer draws zoom * 0.46 * min(W, H*4/3) / radius pixels a unit; size_m is the diameter, so a unit is
  // sizeM / (2 radius) metres, and frameM must fill half the height: the radius cancels
  const zoom = v.frameM > 0 && sizeM > 0 && width > 0 && height > 0
    ? (height * sizeM) / (4 * v.frameM * 0.46 * Math.min(width, (height * 4) / 3))
    : 1;
  return { az: wrap360(modelBearing - v.bearing - 180), el: Math.max(-90, Math.min(90, -v.mark)), zoom };
}

/** The camera of the stage scene (StageGL's Camera), whose world is the game frame itself and whose camera looks along
 * its heading and elevation. A framed view (track, follow) is orthographic, frameM above and below the middle;
 * otherwise the vertical field the host gave for the view's horizontal one (fovV; without it the camera keeps its own). */
export function toStageCamera(v: CameraView): { heading: number; elevation: number; fovDeg?: number; orthoM: number | undefined } {
  const out: { heading: number; elevation: number; fovDeg?: number; orthoM: number | undefined } = {
    heading: wrap360(v.bearing), elevation: Math.max(-90, Math.min(90, v.mark)), orthoM: v.frameM > 0 ? 2 * v.frameM : undefined,
  };
  if (v.fovV && v.fovV > 0) out.fovDeg = v.fovV;
  return out;
}

type CameraHost = Pick<RenderHost, 'CameraFor' | 'CameraFromFeed' | 'VerticalFov'>;

/** Holds the view of one screen. Call setMode when the player picks a mode, update or feed when data arrives (about
 * once a second), drag when the user turns the view by hand, and current every frame. */
export class CameraController {
  mode: CameraMode = 'free';
  private from: CameraView | null = null;
  private to: CameraView | null = null;
  private t0 = 0;
  private asked = 0;
  private host: CameraHost;
  private width = 0;
  private height = 0;
  private ms: number;
  private now: () => number;

  constructor(host: CameraHost, ms = 600, now: () => number = () => performance.now()) {
    this.host = host; this.ms = ms; this.now = now;
  }

  /** the size of the picture drawn, for the vertical field of view; takes effect with the next answer */
  setSize(width: number, height: number): void { this.width = Math.round(width); this.height = Math.round(height); }

  /** a new mode; the next update moves to it from what is shown now. 'free' stops following. */
  setMode(mode: CameraMode): void {
    this.mode = mode;
    this.asked++; // an answer still on its way belongs to the old mode
    if (mode === 'free') this.from = this.to = null;
  }

  /** the user turned the view: the view is theirs until a mode is set again */
  drag(): void { this.setMode('free'); }

  async update(own: CameraOwn, target: CameraContact): Promise<void> {
    if (this.mode === 'free' || !this.host.CameraFor) return;
    const n = ++this.asked;
    await this.take(n, await this.host.CameraFor(this.mode, own, target));
  }

  /** the viewscreen feed's own view (view_bearing, view_mark, fov): used as it is, no mode maths */
  async feed(viewBearing: number, viewMark: number, fov: number): Promise<void> {
    if (this.mode === 'free' || !this.host.CameraFromFeed) return;
    const n = ++this.asked;
    await this.take(n, await this.host.CameraFromFeed(viewBearing, viewMark, fov));
  }

  /** the view to draw now, or null when the view is the user's (free) or no answer has come yet */
  current(): CameraView | null {
    if (!this.to) return null;
    if (!this.from) return this.to;
    const t = Math.min(1, Math.max(0, (this.now() - this.t0) / this.ms));
    return mixViews(this.from, this.to, ease(t));
  }

  private async take(n: number, a: CameraAnswer): Promise<void> {
    if (n !== this.asked || !a.ok) return;
    let view = a.view;
    if (view.fovH > 0 && this.width > 0 && this.height > 0 && this.host.VerticalFov) {
      view = { ...view, fovV: await this.host.VerticalFov(view.fovH, this.width, this.height) };
      if (n !== this.asked) return;
    }
    this.from = this.current();
    this.to = view;
    this.t0 = this.now();
  }
}

// A "mud3d" node's 3D view (waypointmu ui/mud3d, SCENE.md): the engine placed everything and put it in the node's
// "scene" prop; this draws it. The data of a model, planet or star comes from the server that serves the engine's
// pictures, by the asset's content key (mud3d/a/<key>/...), the same in every app. No placement, attitude or camera
// maths here: only scaling to the box and easing from one answer to the next.
import { SceneView } from './sceneView';
import { tween } from './sceneLayout';
import type { RenderHost } from './host';
import { assetHost, placeNodeScene, type NodeScene } from './nodeSceneData';

export interface NodeSceneMount { update(scene: NodeScene): void; dispose(): void }

const EASE_MS = 600;

/** Draws a node's scenes into a canvas that fills its box, redrawing on a new scene, a resize and as models arrive. */
export function mountNodeScene(canvas: HTMLCanvasElement, base = 'mud3d/'): NodeSceneMount {
  let from: NodeScene | null = null;
  let to: NodeScene | null = null;
  let at = 0;
  let raf = 0;
  let alive = true;
  const again = () => { if (alive && !raf) raf = requestAnimationFrame(draw); };
  const view = new SceneView(assetHost(base) as RenderHost, again);
  const draw = () => {
    raf = 0;
    if (!alive || !to) return;
    const w = Math.round(canvas.clientWidth * window.devicePixelRatio), h = Math.round(canvas.clientHeight * window.devicePixelRatio);
    if (w < 2 || h < 2) return;
    if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
    const t = from ? (performance.now() - at) / EASE_MS : 1;
    const parts = placeNodeScene(to, w, h);
    view.draw(canvas, { fovH: to.fov, parts: from && t < 1 ? tween(placeNodeScene(from, w, h), parts, t) : parts });
    if (to.error) {
      const ctx = canvas.getContext('2d')!;
      ctx.fillStyle = '#ff9988'; ctx.font = '13px system-ui, sans-serif'; ctx.textBaseline = 'top';
      ctx.fillText(to.error, 8, 8);
    }
    // how many assets have not drawn, for a person looking at why a dot is a dot
    canvas.title = [...view.errors].map(([k, e]) => `${k}: ${e}`).join('\n');
    if (t < 1) again();
  };
  const resized = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(again);
  resized?.observe(canvas);
  return {
    update(scene) {
      if (to && JSON.stringify(scene) === JSON.stringify(to)) return;
      from = to; to = scene; at = performance.now();
      again();
    },
    dispose() {
      alive = false;
      if (raf) cancelAnimationFrame(raf);
      resized?.disconnect();
      view.dispose();
    },
  };
}

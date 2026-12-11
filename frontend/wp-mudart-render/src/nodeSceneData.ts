// The parts of a "mud3d" node's 3D view that need no canvas (nodeScene.ts draws it): the engine's scene as it comes,
// its scaling to a box, and where its assets are asked for.
import type { ScenePart } from './sceneLayout';
import type { RenderHost } from './host';

/** One part of the engine's "scene" prop (ui/mud3d nodescene.go). x, y and s are in parts of the box's width. */
export interface NodeScenePart {
  key: string; kind: 'model' | 'body' | 'marker' | 'none'; asset?: string; x: number; y: number; s: number;
  az: number; el: number; roll: number; depth: number; marker?: boolean; target?: boolean; label?: string;
  palette?: string; damage?: string[]; error?: string;
}
export interface NodeScene { v: number; fov: number; mag: number; parts: NodeScenePart[]; error?: string }

/** The parts in the pixels of a width by height canvas, as SceneView draws them. */
export function placeNodeScene(scene: NodeScene, width: number, height: number): ScenePart[] {
  return scene.parts.map((p) => ({
    key: p.key, x: width / 2 + p.x * width, y: height / 2 + p.y * width, px: p.s * width, depth: p.depth,
    marker: p.kind === 'marker', target: !!p.target, label: p.label,
    scope: p.asset, model: p.kind === 'model' ? 'model' : undefined, body: p.kind === 'body' ? 'body' : undefined,
    palette: p.palette, damage: p.damage, viewAz: p.az, viewEl: p.el, roll: p.roll, error: p.error,
  }));
}

/** The three calls SceneView draws with, answered from the engine's picture server under `base` ("mud3d/"). */
export function assetHost(base: string, get: (url: string) => Promise<unknown> = async (url) => {
  const r = await fetch(url);
  if (!r.ok) throw new Error(`${url}: ${r.status}`);
  return r.json();
}): Pick<RenderHost, 'ModelMesh' | 'ModelTables' | 'ModelBody'> {
  const at = (key: unknown, what: string) => get(`${base}a/${String(key)}/${what}`) as Promise<never>;
  return {
    ModelMesh: (asset, _path, lod) => at(asset, `mesh?lod=${lod}`),
    ModelTables: (asset, _path, lod, palette) => at(asset, `tables?lod=${lod}&p=${encodeURIComponent(palette)}`),
    ModelBody: (asset) => at(asset, 'body'),
  };
}

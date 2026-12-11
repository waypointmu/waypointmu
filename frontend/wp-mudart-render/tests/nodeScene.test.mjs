import { test } from 'node:test';
import assert from 'node:assert/strict';
import { placeNodeScene, assetHost } from '../src/nodeSceneData.ts';

test('a scene is placed in parts of the width, from the middle, for a box of any shape', () => {
  const scene = { v: 1, fov: 90, mag: 1, parts: [{ key: 'a', kind: 'model', asset: 'k', x: -0.25, y: 0.1, s: 0.5, az: 1, el: 2, roll: 3, depth: 4 }] };
  const [p] = placeNodeScene(scene, 800, 600);
  assert.deepEqual([p.x, p.y, p.px, p.scope, p.model, p.body], [200, 380, 400, 'k', 'model', undefined]);
});

test('assets are asked for by key under the picture server', async () => {
  const asked = [];
  const host = assetHost('mud3d/', async (u) => { asked.push(u); return {}; });
  await host.ModelMesh('k', 'model', 2);
  await host.ModelTables('k', 'model', 2, 'a b', 'light');
  await host.ModelBody('k', 'body');
  assert.deepEqual(asked, ['mud3d/a/k/mesh?lod=2', 'mud3d/a/k/tables?lod=2&p=a%20b', 'mud3d/a/k/body']);
});

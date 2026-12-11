// The scene helpers of the stage (src/mud3deStageGL.ts, mud3deStageDemo.ts) that need no GPU: the rock mesh, the rock's
// colour tables, and the demo fleet, which must be the same every time for a seed (a measurement is repeatable).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { rockMesh, rockTables, placement, LOD_PX } from '../src/mud3deStageGL.ts';
import { makeFleet, rng } from '../src/mud3deStageDemo.ts';

test('a rock is 20 flat faces with unit normals and a radius near 1', () => {
  const m = rockMesh(5);
  assert.equal(m.triangles, 20); assert.equal(m.vertices, 60); assert.equal(m.pos.length, 180); assert.equal(m.ids.length, 240);
  for (let i = 0; i < 20; i++) {
    const n = m.fn.subarray(i * 9, i * 9 + 3);
    assert.ok(Math.abs(Math.hypot(n[0], n[1], n[2]) - 1) < 1e-4);
  }
  assert.deepEqual(Array.from(rockMesh(5).pos), Array.from(m.pos));
  assert.notDeepEqual(Array.from(rockMesh(6).pos), Array.from(m.pos));
});

test('the rock tables have 17 bands on two rows (whole, damaged) and an outline colour for each', () => {
  const t = rockTables();
  assert.equal(t.tabs.length, 17 * 2 * 4); assert.equal(t.rim.length, 2 * 4);
  assert.equal(t.tabs[3], 255);
});

test('the level thresholds rise', () => {
  for (let i = 1; i < LOD_PX.length; i++) assert.ok(LOD_PX[i] > LOD_PX[i - 1]);
});

test('a fleet is the same for a seed and different for another', () => {
  const stage = { newScene() {
    const c = 700;
    return { n: 0, cap: c, px: new Float64Array(c), py: new Float64Array(c), pz: new Float64Array(c), heading: new Float32Array(c), pitch: new Float32Array(c), roll: new Float32Array(c), size: new Float32Array(c), model: new Uint16Array(c), palette: new Uint16Array(c), hurt: new Uint32Array(c) };
  } };
  const models = [{ index: 0, sizeM: 700, palettes: 3 }, { index: 1, sizeM: 240, palettes: 1 }];
  const a = makeFleet(stage, models, 2, 50, 200, 4, 7, true), b = makeFleet(stage, models, 2, 50, 200, 4, 7, true), c = makeFleet(stage, models, 2, 50, 200, 4, 8, true);
  assert.equal(a.scene.n, 250);
  assert.deepEqual(Array.from(a.scene.px.subarray(0, 250)), Array.from(b.scene.px.subarray(0, 250)));
  assert.notDeepEqual(Array.from(a.scene.px.subarray(0, 50)), Array.from(c.scene.px.subarray(0, 50)));
  for (let i = 0; i < 50; i++) { assert.ok(a.scene.model[i] <= 1); assert.ok(a.scene.palette[i] < models[a.scene.model[i]].palettes); }
  for (let i = 50; i < 250; i++) assert.equal(a.scene.model[i], 2);
  // the first four ships are near and ahead of the camera
  for (let i = 0; i < 4; i++) assert.ok(a.scene.px[i] > 800 && a.scene.px[i] < 2400);
  const x0 = a.scene.px[10];
  a.step(1);
  assert.notEqual(a.scene.px[10], x0);
  assert.equal(typeof rng(1)(), 'number');
});

test('starboard (model +y) is placed at heading - 90 and the ship keeps its top up: no mirroring', () => {
  const rad = Math.PI / 180;
  const near = (a, b) => a.forEach((v, i) => assert.ok(Math.abs(v - b[i]) < 1e-9, `${a} is not ${b}`));
  const cross = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
  for (const h of [0, 90, 215]) {
    const [xx, xy, xz, yx, yy, yz] = placement(h * rad, 0, 0);
    near([xx, xy, xz], [Math.cos(h * rad), Math.sin(h * rad), 0]);
    near([yx, yy, yz], [Math.cos((h - 90) * rad), Math.sin((h - 90) * rad), 0]);
    near(cross([yx, yy, yz], [xx, xy, xz]), [0, 0, 1]); // the shader's z axis
  }
  // positive roll lifts the port side (model -y), as in the engine
  const [, , , , , yz] = placement(0, 0, 30 * rad);
  assert.ok(-yz > 0.49);
});

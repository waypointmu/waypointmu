// Camera follow modes on the web side (src/camera.ts): the conversion of a view to the renderers' cameras and the
// smoothing. The mode maths itself is Go's and is tested there; the directions below are what it answers for a level
// ship heading 0 (forward 0, aft 180, port 90, starboard 270).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { CameraController, lerpAngle, toOrbitView, toStageCamera } from '../src/camera.ts';
import { orbitBasis } from '../src/mud3deGL.ts';

const view = (bearing, mark = 0, frameM = 0, fovH = 90) => ({ bearing, mark, roll: 0, frameM, fovH });
const dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];

// a known lopsided ship in model space: x forward, y starboard, z up
const MARKS = { nose: [1, 0, 0], stern: [-1, 0, 0], starboard: [0, 1, 0], port: [0, -1, 0] };
const seen = (v) => {
  const { dir, right } = orbitBasis(v.az, v.el);
  const names = Object.keys(MARKS);
  const nearest = (axis) => names.reduce((a, b) => (dot(MARKS[b], axis) > dot(MARKS[a], axis) ? b : a));
  return { face: nearest(dir), onRight: nearest(right) };
};

test('each quarter shows the side of a ship ahead of it that the own ship would see', () => {
  // the contact flies the same way as the own ship (heading 0) and lies in the direction looked at
  assert.deepEqual(seen(toOrbitView(view(0), 100, 800, 600)), { face: 'stern', onRight: 'starboard' });
  assert.deepEqual(seen(toOrbitView(view(180), 100, 800, 600)), { face: 'nose', onRight: 'port' });
  assert.deepEqual(seen(toOrbitView(view(90), 100, 800, 600)), { face: 'starboard', onRight: 'nose' });
  assert.deepEqual(seen(toOrbitView(view(270), 100, 800, 600)), { face: 'port', onRight: 'stern' });
});

test('looking up at a ship shows its underside, and a ship turned round shows its nose', () => {
  assert.equal(toOrbitView(view(0, 30), 100, 800, 600).el, -30);
  assert.deepEqual(seen(toOrbitView(view(0), 100, 800, 600, 180)), { face: 'nose', onRight: 'port' });
});

test('a framed view fills half the height with frameM metres', () => {
  const W = 800, H = 600, sizeM = 400, radius = 7;
  const { zoom } = toOrbitView(view(0, 0, 0.6 * sizeM), sizeM, W, H);
  const pxPerUnit = (zoom * 0.46 * Math.min(W, (H * 4) / 3)) / radius;
  const unitsInHalfFrame = (0.6 * sizeM) / (sizeM / (2 * radius));
  assert.ok(Math.abs(pxPerUnit * unitsInHalfFrame - H / 2) < 1e-9);
  assert.equal(toOrbitView(view(0), sizeM, W, H).zoom, 1);
});

test('the stage camera looks along the view, since its world is the game frame', () => {
  const c = toStageCamera({ ...view(270, 10), fovV: 58 });
  assert.equal(c.heading, 270);
  assert.equal(c.elevation, 10);
  assert.equal(c.orthoM, undefined);
  assert.equal(c.fovDeg, 58);
  assert.equal(toStageCamera(view(0)).fovDeg, undefined); // no vertical from the host: the camera keeps its own
  assert.equal(toStageCamera(view(0, 0, 120)).orthoM, 240);
});

test('angles turn the short way round', () => {
  assert.equal(lerpAngle(350, 10, 0.5), 0);
  assert.equal(lerpAngle(10, 350, 0.25), 5);
  assert.equal(lerpAngle(0, 90, 1), 90);
});

test('the controller eases between answers, a drag frees the view, and a mode takes it back', async () => {
  let now = 0, next = view(350);
  const host = { CameraFor: async () => ({ ok: true, view: next }), CameraFromFeed: async (bearing, mark, fov) => ({ ok: true, view: view(bearing, mark, 0, fov) }) };
  const c = new CameraController(host, 100, () => now);
  const own = { bearing: 0, mark: 0, roll: 0 }, target = { bearing: 0, mark: 0, sizeM: 0 };
  await c.update(own, target);
  assert.equal(c.current(), null); // free until a mode is set
  c.setMode('forward');
  await c.update(own, target);
  assert.equal(c.current().bearing, 350);
  next = view(10);
  await c.update(own, target);
  now = 50;
  assert.equal(c.current().bearing, 0);
  now = 100;
  assert.equal(c.current().bearing, 10);
  c.drag();
  assert.equal(c.mode, 'free');
  assert.equal(c.current(), null);
  c.setMode('track');
  await c.feed(45, 5, 90);
  assert.equal(c.current().bearing, 45);
});

test('an answer that arrives after the view was freed is dropped', async () => {
  let done;
  const host = { CameraFor: () => new Promise((r) => { done = r; }) };
  const c = new CameraController(host);
  c.setMode('aft');
  const p = c.update({ bearing: 0, mark: 0, roll: 0 }, { bearing: 0, mark: 0, sizeM: 0 });
  c.drag();
  done({ ok: true, view: view(180) });
  await p;
  assert.equal(c.current(), null);
});

test('the vertical field comes from the host, for the size of the picture', async () => {
  const asked = [];
  const host = { CameraFor: async () => ({ ok: true, view: view(0) }), VerticalFov: async (h, w, ht) => { asked.push([h, w, ht]); return 73.74; } };
  const c = new CameraController(host);
  c.setSize(800, 600);
  c.setMode('forward');
  await c.update({ bearing: 0, mark: 0, roll: 0 }, { bearing: 0, mark: 0, sizeM: 0 });
  assert.deepEqual(asked, [[90, 800, 600]]);
  assert.equal(toStageCamera(c.current()).fovDeg, 73.74);
});

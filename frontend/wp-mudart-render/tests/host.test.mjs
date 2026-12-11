// The host contract (src/host.ts), the view choice (src/m3b.ts) and the frame-time governor (src/governor.ts).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { RENDER_API_VERSION, checkHost } from '../src/host.ts';
import { pickView } from '../src/m3b.ts';
import { govern, newGovernor } from '../src/governor.ts';

test('a host written for another API version is refused with a clear message', () => {
  assert.equal(checkHost({ apiVersion: RENDER_API_VERSION }).apiVersion, RENDER_API_VERSION);
  assert.throws(() => checkHost({ apiVersion: RENDER_API_VERSION + 1 }), /cannot be driven by a host written for/);
});

test('the best picture a surface can draw is chosen, with the text last', () => {
  const rich = { webgl: true, go: true, mudart: true }, offer = { recipe: true, baked: true };
  assert.equal(pickView(rich, offer), 'webgl');
  assert.equal(pickView({ ...rich, webgl: false }, offer), 'go');
  assert.equal(pickView({ webgl: false, go: false, mudart: true }, offer), 'mudart');
  assert.equal(pickView({ webgl: false, go: false, mudart: false }, offer), 'text');
  assert.equal(pickView(rich, { recipe: false, baked: true }), 'mudart');
  assert.equal(pickView(rich, { recipe: false, baked: false }), 'text');
});

test('a choice is kept when the surface can do it, and ignored when it cannot', () => {
  const s = { webgl: true, go: true, mudart: true }, offer = { recipe: true, baked: true };
  assert.equal(pickView(s, offer, 'go'), 'go');
  assert.equal(pickView({ ...s, go: false }, offer, 'go'), 'webgl');
  assert.equal(pickView(s, { recipe: true, baked: false }, 'mudart'), 'webgl');
});

test('the governor steps down after three slow frames and up after thirty fast ones', () => {
  let g = newGovernor();
  for (let i = 0; i < 2; i++) g = govern(g, 50);
  assert.equal(g.scale, 1);
  g = govern(g, 50);
  assert.equal(g.scale, 0.875);
  for (let i = 0; i < 29; i++) g = govern(g, 10);
  assert.equal(g.scale, 0.875);
  g = govern(g, 10);
  assert.equal(g.scale, 1);
});

test('at the lowest scale the governor lowers the detail, and never goes past its limits', () => {
  let g = newGovernor();
  for (let i = 0; i < 100; i++) g = govern(g, 200);
  assert.equal(g.scale, 0.5);
  assert.equal(g.lodBias, 2);
  for (let i = 0; i < 400; i++) g = govern(g, 5);
  assert.equal(g.scale, 1);
  assert.equal(g.lodBias, 0);
});

test('a frame inside the budget leaves things as they are', () => {
  const g = govern({ scale: 0.75, lodBias: 1, slow: 2, fast: 5 }, 25);
  assert.deepEqual(g, { scale: 0.75, lodBias: 1, slow: 0, fast: 0 });
});

test('the capability ladder: host 3, JavaScript with WebGL 3, a script alone 0', async () => {
  const { capabilitiesFor, stubCairnHook } = await import('../src/cairnHost.ts');
  assert.deepEqual(capabilitiesFor({ nativeAbi: true, webgl: false, javascript: false }), { backend: 'host', maxLevel: 3, recipe: true, zoneLayers: true });
  assert.deepEqual(capabilitiesFor({ nativeAbi: false, webgl: true, javascript: true }), { backend: 'webgl', maxLevel: 3, recipe: true, zoneLayers: true });
  assert.equal(capabilitiesFor({ nativeAbi: false, webgl: true, javascript: false }).maxLevel, 0); // Lua has no WebGL
  assert.equal(capabilitiesFor({ nativeAbi: false, webgl: false, javascript: true }).backend, 'script');
  const hook = stubCairnHook();
  assert.equal(hook.capabilities().maxLevel, 0);
  await assert.rejects(hook.render({ model: 'x', size: 100, heading: 0, elevation: 0 }), /^Error: mud3d: render is not implemented/);
  hook.unload('x');
});

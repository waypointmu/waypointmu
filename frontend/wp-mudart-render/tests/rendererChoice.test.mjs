// Which renderer draws (src/rendererChoice.ts) and how the status bar names it (src/perfStore.ts).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { classifyGpu, describeChoice, resolveRenderer } from '../src/rendererChoice.ts';
import { perfSummary, perfTooltip } from '../src/perfStore.ts';

const gpu = (extra = {}) => ({ webgl2: true, software: false, renderer: 'ANGLE (Apple, ANGLE Metal Renderer: Apple M4, Unspecified Version)', ...extra });

test('software GL is told from a graphics card by the renderer name', () => {
  assert.equal(classifyGpu('ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero) (0x0000C0DE)), SwiftShader driver)'), true);
  assert.equal(classifyGpu('llvmpipe (LLVM 15.0.7, 256 bits)'), true);
  assert.equal(classifyGpu('Microsoft Basic Render Driver'), true);
  assert.equal(classifyGpu('ANGLE (Apple, ANGLE Metal Renderer: Apple M4, Unspecified Version)'), false);
  assert.equal(classifyGpu('ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 Direct3D11 vs_5_0 ps_5_0, D3D11)'), false);
  assert.equal(classifyGpu(''), false);
});

test('Auto is WebGL on a graphics card and Go otherwise; the other two are what they say, as far as they can be', () => {
  assert.equal(resolveRenderer('auto', gpu()), 'webgl');
  assert.equal(resolveRenderer('auto', gpu({ software: true })), 'go');
  assert.equal(resolveRenderer('auto', gpu({ webgl2: false })), 'go');
  assert.equal(resolveRenderer('go', gpu()), 'go');
  assert.equal(resolveRenderer('webgl', gpu()), 'webgl');
  assert.equal(resolveRenderer('webgl', gpu({ software: true })), 'webgl'); // asked for: the owner may want to see how slow it is
  assert.equal(resolveRenderer('webgl', gpu({ webgl2: false })), 'go');    // there is none
});

test('the reason is told', () => {
  assert.match(describeChoice('auto', gpu()), /WebGL draws/);
  assert.match(describeChoice('auto', gpu({ software: true, renderer: 'SwiftShader' })), /software.*Go draws/);
  assert.match(describeChoice('auto', gpu({ webgl2: false })), /no WebGL/);
  assert.match(describeChoice('webgl', gpu({ webgl2: false })), /not available/);
  assert.match(describeChoice('go', gpu()), /Go/);
});

test('the status bar starts with the renderer and shows its own wording', () => {
  const e = { id: 1, at: 0, key: 'k', kind: 'mud3de', label: 'ship', facts: [], tag: 'WebGL',
    parts: [{ name: 'frame', ms: 3.1, show: true, text: '3.1 ms' }, { name: 'fps', ms: 60, show: true, text: '60 fps' }, { name: 'cpu', ms: 0.1 }] };
  assert.equal(perfSummary(e), 'WebGL 3.1 ms · 60 fps');
  const go = { ...e, tag: 'Go', parts: [{ name: 'render', ms: 6, show: true, text: '6 ms render' }, { name: 'transfer', ms: 9, show: true, text: '9 ms transfer' }, { name: 'encode', ms: 4 }] };
  assert.equal(perfSummary(go), 'Go 6 ms render · 9 ms transfer');
  assert.match(perfTooltip(go, []), /ship \(mud3de, Go\)/);
  assert.match(perfTooltip(go, []), /encode: 4 ms/);
  assert.equal(perfSummary({ ...e, tag: undefined, parts: [{ name: 'a', ms: 2, show: true }] }), 'a 2 ms'); // nothing else changed
});

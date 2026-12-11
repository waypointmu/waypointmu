// The arrays Go sends for the window's WebGL renderer (src/mud3deGL.ts): decoded as they were written.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { decodeMesh, decodeTables, f32, i32 } from '../src/mud3deGL.ts';

const b64 = (typed) => Buffer.from(typed.buffer, typed.byteOffset, typed.byteLength).toString('base64');

test('float and integer arrays come back as written, aligned', () => {
  const f = new Float32Array([0, 1.5, -2.25, 1e-3, 350]);
  assert.deepEqual(Array.from(f32(b64(f))), Array.from(f));
  const i = new Int32Array([0, 1, -7, 65535, 2 ** 30]);
  assert.deepEqual(Array.from(i32(b64(i))), Array.from(i));
  assert.equal(f32('').length, 0);
});

test('a mesh decodes to typed arrays of the sizes Go made', () => {
  const nv = 6; // two triangles
  const m = {
    radius: 350, smooth: true, faces: 1, triangles: 2, vertices: nv,
    pos: b64(new Float32Array(3 * nv)), cn: b64(new Float32Array(3 * nv)), fn: b64(new Float32Array(3 * nv)), ids: b64(new Int32Array(4 * nv)),
    faceN: b64(new Float32Array(4)), faceI: b64(new Int32Array(4)), partZone: [0, 1], slots: ['hull'], glows: [],
  };
  const d = decodeMesh(m, ['bridge', 'hull']);
  assert.equal(d.pos.length, 3 * nv); assert.equal(d.cn.length, 3 * nv); assert.equal(d.fn.length, 3 * nv); assert.equal(d.ids.length, 4 * nv);
  assert.equal(d.faceN.length, 4 * d.faces); assert.equal(d.faceI.length, 4 * d.faces);
  assert.ok(d.partZone instanceof Int32Array); assert.deepEqual(d.zones, ['bridge', 'hull']);
  const again = decodeMesh(m, ['bridge', 'hull']);
  assert.deepEqual(Array.from(again.pos), Array.from(d.pos));
});

test('colour tables: 0xAABBGGRR is the bytes R, G, B, A of a texture', () => {
  const tabs = new Uint32Array([0xff3322aa, 0x80ffee00]);
  const t = decodeTables({ tabs: b64(tabs), rim: [0xff0000ff, 0xff00ff00], crease: [0xffff0000], glowRGB: [[1, 2, 3]], hurt: [255, 42, 26], palette: '' });
  assert.deepEqual(Array.from(t.tabs.slice(0, 4)), [0xaa, 0x22, 0x33, 0xff]);
  assert.deepEqual(Array.from(t.rim), [0xff, 0, 0, 0xff, 0, 0xff, 0, 0xff]);
  assert.deepEqual(Array.from(t.crease), [0, 0, 0xff, 0xff]);
});

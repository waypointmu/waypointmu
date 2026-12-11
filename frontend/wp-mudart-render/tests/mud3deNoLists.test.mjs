// A model with no lights (a converted planet) came out of Go with "glows": null, and the window threw
// "null is not an object (evaluating 'e.glows.length')". The packer must treat a missing list as an empty one, and the
// real export of such a model (tests/fixtures/planet-d-lod0.json, made by the Go test DumpNoGlowFixture) must decode.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { decodeMesh, decodeTables } from '../src/mud3deGL.ts';

const b64 = (typed) => Buffer.from(typed.buffer, typed.byteOffset, typed.byteLength).toString('base64');

function bare(extra = {}) {
  const nv = 3;
  return {
    radius: 10, smooth: false, faces: 1, triangles: 1, vertices: nv,
    pos: b64(new Float32Array(3 * nv)), cn: b64(new Float32Array(3 * nv)), fn: b64(new Float32Array(3 * nv)), ids: b64(new Int32Array(4 * nv)),
    faceN: b64(new Float32Array(4)), faceI: b64(new Int32Array(4)), partZone: [0], slots: ['hull'], glows: [], ...extra,
  };
}

test('a mesh with null or missing lists decodes, with empty lists', () => {
  for (const extra of [{ glows: null }, { glows: undefined }, { partZone: null, slots: null, glows: null }]) {
    const d = decodeMesh(bare(extra), null);
    assert.ok(Array.isArray(d.glows)); assert.equal(d.glows.length, 0);
    assert.ok(d.partZone instanceof Int32Array); assert.ok(Array.isArray(d.slots)); assert.ok(Array.isArray(d.zones));
  }
});

test('colour tables with null or missing lists decode, with empty lists', () => {
  const t = decodeTables({ tabs: b64(new Uint32Array([1, 2])), rim: null, crease: undefined, glowRGB: null, hurt: undefined, palette: '' });
  assert.equal(t.rim.length, 0); assert.equal(t.crease.length, 0); assert.equal(t.glow.length, 0); assert.equal(t.hurt.length, 3);
});

test('the real export of a model with no lights decodes and none of its lists is null', () => {
  const fx = JSON.parse(readFileSync(new URL('./fixtures/planet-d-lod0.json', import.meta.url), 'utf8'));
  const text = JSON.stringify(fx);
  assert.ok(!text.includes(':null') && !text.includes('[null'), 'a null list in the export');
  const d = decodeMesh({ ...fx.mesh, zones: undefined }, fx.mesh.info.zones);
  assert.equal(d.glows.length, 0);
  assert.equal(d.pos.length, 3 * d.vertices);
  const t = decodeTables(fx.tables);
  assert.ok(t.rim.length > 0 && t.glow.length === 0);
  // the code that reads .length of the lists, as the renderer does when it uploads
  assert.doesNotThrow(() => { for (const l of [d.glows, d.partZone, d.slots, d.zones, t.glow]) void l.length; });
});

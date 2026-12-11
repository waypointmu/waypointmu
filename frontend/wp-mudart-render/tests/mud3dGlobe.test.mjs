// The globe of a version 2 model (src/mud3dGlobe.ts): the inflater, the parser and the per-pixel drawing.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { deflateRawSync } from 'node:zlib';
import { inflateRaw, parseGlobe, renderGlobe, slotRamps } from '../src/mud3dGlobe.ts';
import { parseModel } from '../src/mud3d.ts';

const b64 = (bytes) => Buffer.from(bytes).toString('base64');
const pack = (bytes) => b64(deflateRawSync(Buffer.from(bytes), { level: 9 }));

test('the inflater agrees with zlib on stored, fixed and dynamic blocks', () => {
  const cases = [
    new Uint8Array(0),
    Uint8Array.from({ length: 300 }, (_, i) => i % 7),
    Uint8Array.from({ length: 20000 }, (_, i) => (i * i * 31 + (i >> 3)) & 255),
    new Uint8Array(70000).fill(3),
  ];
  for (const bytes of cases) {
    for (const level of [0, 1, 9]) {
      const z = deflateRawSync(Buffer.from(bytes), { level });
      assert.deepEqual(inflateRaw(new Uint8Array(z), bytes.length), bytes, `level ${level}, ${bytes.length} bytes`);
    }
  }
  const z = new Uint8Array(deflateRawSync(Buffer.from([1, 2, 3, 4])));
  assert.throws(() => inflateRaw(z, 3));
  assert.throws(() => inflateRaw(z, 5));
  assert.throws(() => inflateRaw(z.subarray(0, 2), 4));
});

const earth = (extra = {}) => {
  const rings = 24, seg = 48;
  const cells = Uint8Array.from({ length: rings * seg }, (_, i) => ((i % seg) + Math.floor(i / seg)) % 9 < 4 ? 0 : 1);
  return {
    mud3d: 2, kind: 'globe', name: 'earth', q: 1, radius: 40,
    slots: { sea: ['#6fa6e0', '#2f6fc0', '#173a6a', '#ffffff'], land: ['#9cc27c', '#5f9a4a', '#2e5428', '#ffffff'], ring: ['#efe2c4', '#c4b08a', '#6a5a40', '#ffffff'] },
    globe: { r: 40, tilt: 20, rings, seg, cells: pack(cells), ...extra },
  };
};

test('a version 2 model with only a globe parses, and a bad one is refused', () => {
  const m = parseModel(earth());
  assert.equal(m.kind, 'globe');
  assert.equal(m.faces.length, 0);
  assert.equal(m.globe.rings, 24);
  assert.equal(m.aspect, 1);
  assert.throws(() => parseModel(earth({ cells: pack([1, 2, 3]) })));
  assert.throws(() => parseModel(earth({ squash: 0.9 })));
  assert.throws(() => parseModel(earth({ ring: { inner: 2, outer: 1, slot: 'ring' } })));
  assert.throws(() => parseModel({ ...earth(), globe: undefined, f: undefined }));
});

const draw = (m, az, el, w = 160) => {
  const ramps = slotRamps(m.slots, m.slotNames, {});
  return renderGlobe(m.globe, { az, el, width: w, height: Math.round(w * 0.75), scale: (0.48 * Math.min(w, w * 0.75 * m.aspect)) / m.radius, ramps, samples: 2 });
};
const covered = (px) => { let n = 0; for (let i = 3; i < px.length; i += 4) if (px[i] > 128) n++; return n; };

test('the globe is a round, turning, lit ball', () => {
  const m = parseModel(earth());
  const a = draw(m, 0, 20);
  const disc = covered(a);
  const expect = Math.PI * (0.48 * 120) ** 2 * (40 / 40) ** 2;
  assert.ok(Math.abs(disc - expect) / expect < 0.06, `${disc} pixels, expected about ${Math.round(expect)}`);
  assert.notDeepEqual(a, draw(m, 90, 20), 'turning changed nothing');
  assert.deepEqual(a, draw(m, 0, 20), 'drawing is not repeatable');
  // the lit side is lighter than the far edge: the upper left against the lower right of the disc
  const at = (px, x, y) => px[(y * 160 + x) * 4] + px[(y * 160 + x) * 4 + 1] + px[(y * 160 + x) * 4 + 2];
  assert.ok(at(a, 60, 40) > at(a, 100, 80));
});

test('the ring is seen from above and nearly vanishes edge-on', () => {
  const m = parseModel(earth({ ring: { inner: 1.3, outer: 2, slot: 'ring' }, tilt: 0 }));
  const edge = covered(draw(m, 0, 0));
  const above = covered(draw(m, 0, 70));
  assert.ok(above > edge * 1.3, `${above} from above, ${edge} edge-on`);
});

test('smooth 0 keeps flat cells and a higher smooth never leaves a stair of single colours', () => {
  const flat = parseModel(earth({ smooth: 0 }));
  const soft = parseModel(earth({ smooth: 1 }));
  const colours = (px) => new Set(Array.from({ length: px.length / 4 }, (_, i) => px.slice(4 * i, 4 * i + 3).join(',')));
  assert.ok(colours(draw(soft, 20, 10)).size > colours(draw(flat, 20, 10)).size, 'smoothing adds in-between colours');
});

test('parseGlobe takes the clouds and the ring bands', () => {
  const g = parseGlobe({ ...earth().globe, clouds: { slot: 'land', rings: 2, seg: 4, cells: pack([0, 255, 9, 9, 1, 2, 3, 4]) }, ring: { inner: 1.2, outer: 2.4, slot: 'ring', bands: b64([255, 0, 128]) } }, ['sea', 'land', 'ring']);
  assert.equal(g.clouds.cells.length, 8);
  assert.deepEqual([...g.ring.bands], [255, 0, 128]);
});

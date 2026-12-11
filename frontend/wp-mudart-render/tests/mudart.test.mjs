// The preview draws compiled art as a client does (src/mudart.ts). The vectors are cairn's own, read from a
// cairn-lua checkout beside the Studio; without one that test is skipped.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { frame, hitRect, renderArt } from '../src/mudart.ts';

function vectorDir() {
  for (let dir = dirname(fileURLToPath(import.meta.url)); dir !== dirname(dir); dir = dirname(dir)) {
    const v = join(dir, 'cairn-lua', 'tests', 'vectors', 'mudart');
    if (existsSync(join(v, 'index.txt'))) return v;
  }
  return null;
}

// numbers within 1e-6, as the vectors ask
function same(got, want, path) {
  if (typeof want === 'number' && typeof got === 'number') {
    assert.ok(Math.abs(got - want) < 1e-6, `${path}: ${got} is not ${want}`);
    return;
  }
  if (typeof want !== 'object' || want === null) {
    assert.equal(got, want, path);
    return;
  }
  assert.deepEqual(Object.keys(got).sort(), Object.keys(want).sort(), path);
  for (const k of Object.keys(want)) same(got[k], want[k], `${path}.${k}`);
}

const dir = vectorDir();

test('the frames are cairn’s vectors', { skip: dir ? false : 'cairn-lua is not beside the Studio' }, () => {
  const names = ['index.txt', 'index-0.2.txt'].filter((f) => existsSync(join(dir, f)))
    .flatMap((f) => readFileSync(join(dir, f), 'utf8').split(/\s+/).filter(Boolean));
  assert.ok(names.length >= 6);
  for (const name of names) {
    const c = JSON.parse(readFileSync(join(dir, `${name}.json`), 'utf8'));
    same(frame(c.mudart, c.state), c.expect, name);
  }
});

const art = {
  format: 1, source: 'art/t.svg', viewBox: [0, 0, 100, 100],
  layers: [
    { id: null, box: [0, 0, 100, 100], svg: '<rect/>' },
    { id: 'row', box: [0, 0, 50, 10], origin: [25, 5], svg: '', repeat: true },
    { id: 'name', box: [0, 0, 10, 10], svg: '<text>{{text}}</text>', slots: { text: '' }, parent: 'row', repeat: true },
    { id: 'needle', box: [40, 40, 2, 20], origin: [41, 50], transform: [1, 0, 0, 1, 5, 0], svg: '<line stroke="{{stroke}}"/>', slots: { stroke: '#f90' } },
  ],
};

test('the window’s drawing names its parts and rows', () => {
  assert.ok(!renderArt(art).svg.includes('<text>'));
  const { svg, hits } = renderArt(art, {
    rows: { row: [{ key: 'a', clickable: true, self: { y: 12 }, parts: [{ ref: 'name', attrs: { text: 'A' } }] }] },
  });
  assert.ok(svg.includes('<g data-item="name@a" data-part="name" data-row="a"><g transform="translate(0 12)"><text>A</text></g></g>'), svg);
  assert.equal(hits.length, 1);
  assert.equal(hitRect(hits[0]), '<rect data-hit="row" x="0" y="12" width="50" height="10" fill="transparent"/>');
});

test('one-way scale and skew are applied about the origin, and a picture goes in its own box', () => {
  const doc = {
    format: 1, source: 'art/t.svg', viewBox: [0, 0, 100, 100],
    layers: [
      { id: 'a', box: [10, 10, 20, 20], origin: [20, 20], svg: '<rect/>' },
      { id: 'p', box: [40, 40, 10, 10], png_box: [35, 35, 20, 20], png: 'art/t.p.png' },
    ],
  };
  const f = frame(doc, { parts: { a: { scaleX: 2, skewX: 10, scale: 1.5 }, p: { x: 1 } }, draws: 'full' });
  assert.ok(f.layers[0].svg.includes('translate(20 20) skewX(10) scale(3 1.5) translate(-20 -20)'), f.layers[0].svg);
  assert.deepEqual([f.layers[1].x, f.layers[1].y, f.layers[1].w], [36, 35, 20]);
  assert.deepEqual(f.boxes.p, [41, 40, 10, 10]);
});

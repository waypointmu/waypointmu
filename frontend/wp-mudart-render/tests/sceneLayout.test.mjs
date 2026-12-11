import { test } from 'node:test';
import assert from 'node:assert/strict';
import { tween, placeLabels } from '../src/sceneLayout.ts';

const part = (key, x, y, extra = {}) => ({ key, x, y, px: 40, depth: 1000, marker: false, target: false, viewAz: 0, viewEl: 0, roll: 0, label: key, ...extra });

test('tween eases by key, turns the short way, and invents nothing', () => {
  const got = tween([part('a', 0, 0, { viewAz: 350 }), part('gone', 1, 1)], [part('a', 100, 50, { viewAz: 10 }), part('new', 5, 5)], 0.5);
  assert.deepEqual(got.map((p) => [p.key, p.x, p.y]), [['a', 50, 25], ['new', 5, 5]]);
  assert.equal(got[0].viewAz % 360, 0);
});

test('labels never overlap each other or a blocked box', () => {
  const parts = Array.from({ length: 8 }, (_, i) => part(`ship ${i}`, 400 + i, 300));
  const blocked = [{ x: 380, y: 320, w: 40, h: 12 }];
  const labels = placeLabels(parts, () => 40, (s) => s.length * 7, 800, 600, 18, blocked);
  assert.ok(labels.length >= 6, `${labels.length} placed`);
  const boxes = [...blocked, ...labels.map((l) => l.box)];
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
    const a = boxes[i], b = boxes[j];
    assert.ok(!(a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h), `${i} over ${j}`);
  }
});

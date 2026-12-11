// The planet viewer's settings and recipe edits (src/planetParams.ts, src/planetGL.ts applyView).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { DEFAULT_SETTINGS, GROUPS, bodyOf, getPath, goRequest, hasGroup, lightVector, setPath } from '../src/planetParams.ts';
import { ROW, applyView } from '../src/planetRows.ts';

test('the default light is the one the Go renderer has always used', () => {
  const l = lightVector(DEFAULT_SETTINGS.lightAz, DEFAULT_SETTINGS.lightEl);
  assert.ok(Math.abs(l[0] - -0.55) < 0.02 && Math.abs(l[1] - 0.35) < 0.02 && Math.abs(l[2] - -0.76) < 0.02, String(l));
  const n = Math.hypot(...lightVector(80, 40));
  assert.ok(Math.abs(n - 1) < 1e-9);
});

test('setPath edits a copy: objects, lists, and removal', () => {
  const r = { planet: { atmo: { thick: 0.1 }, land: [[0, '#000000'], [1, '#ffffff']] } };
  const a = setPath(r, 'planet.atmo.thick', 0.3);
  assert.equal(getPath(a, 'planet.atmo.thick'), 0.3);
  assert.equal(getPath(r, 'planet.atmo.thick'), 0.1);
  assert.equal(getPath(setPath(r, 'planet.land.1.1', '#aabbcc'), 'planet.land.1.1'), '#aabbcc');
  assert.equal(getPath(setPath(r, 'planet.atmo', undefined), 'planet.atmo'), undefined);
  assert.equal(getPath(setPath(r, 'planet.clouds.cover', 0.5), 'planet.clouds.cover'), 0.5);
});

test('groups are there or can be added, by what the recipe holds', () => {
  const body = bodyOf({ planet: { atmo: { thick: 0.1 } } }).o;
  const atmo = GROUPS.find((g) => g.id === 'atmo');
  const clouds = GROUPS.find((g) => g.id === 'clouds');
  assert.equal(hasGroup(body, atmo), true);
  assert.equal(hasGroup(body, clouds), false);
  assert.equal(hasGroup(body, GROUPS.find((g) => g.id === 'body')), true);
});

test('the layer switches zero the same rows the Go renderer does', () => {
  const t = new Float32Array(64 * 4).fill(1);
  const v = applyView(t, ['atmo', 'rings', 'clouds', 'glow']);
  assert.equal(v[ROW.atmo * 4 + 3], 0);
  assert.equal(v[ROW.ring * 4 + 3], 0);
  assert.equal(v[ROW.clouds2 * 4 + 2], 0);
  assert.equal(v[ROW.star * 4 + 3], 0);
  assert.equal(t[ROW.atmo * 4 + 3], 1, 'the recipe table is not changed');
});

test('the request to Go carries the same view', () => {
  const r = goRequest({ ...DEFAULT_SETTINGS, az: 90, off: ['clouds'], cloudOpacity: 0.7 }, 800, 600, 3);
  assert.equal(r.CloudOpacity, 0);
  assert.ok(Math.abs(r.Spin - Math.PI / 2) < 1e-9);
  assert.equal(r.W, 800);
});

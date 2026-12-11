// The camera's conformance vectors (waypointmu ui/mud3d/testdata/camera_vectors.json fixes what Go's CameraFor
// answers): toOrbitView and toStageCamera turn each of those views into the renderers' angles as SPEC.md section 10
// says. The file is the engine checkout's, beside this repository.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { toOrbitView, toStageCamera } from '../src/camera.ts';

const file = new URL('../../../../../waypointmu/ui/mud3d/testdata/camera_vectors.json', import.meta.url);
const wrap = (d) => ((d % 360) + 360) % 360;
const near = (a, b, what) => assert.ok(Math.abs(a - b) < 1e-6, `${what}: ${a}, want ${b}`);
const nearAngle = (a, b, what) => near(((a - b + 540) % 360) - 180, 0, what);

test('every camera vector converts to the renderers as SPEC says', { skip: !existsSync(file) && 'no engine checkout beside this one' }, () => {
  const rows = JSON.parse(readFileSync(file, 'utf8'));
  assert.ok(rows.length >= 28);
  const size = 200, W = 800, H = 600;
  for (const [i, row] of rows.entries()) {
    if (!row.ok) { assert.equal(row.mode, 'free', `row ${i}: only free keeps the user's view`); continue; }
    const [bearing, mark, roll, frameM, fovH] = row.view;
    const v = { bearing, mark, roll, frameM, fovH };
    const orbit = toOrbitView(v, size, W, H, 0);
    nearAngle(orbit.az, wrap(-bearing - 180), `row ${i} az`);
    near(orbit.el, -mark, `row ${i} el`);
    // framed: 2 * frameM metres fill the height (the viewer draws zoom * 0.46 * min(W, H*4/3) pixels a radius)
    if (frameM > 0) near((orbit.zoom * 0.46 * Math.min(W, (H * 4) / 3) * (4 * frameM)) / size, H, `row ${i} zoom`);
    else assert.equal(orbit.zoom, 1, `row ${i} zoom`);
    const stage = toStageCamera(v);
    nearAngle(stage.heading, bearing, `row ${i} heading`);
    near(stage.elevation, mark, `row ${i} elevation`);
    assert.equal(stage.orthoM, frameM > 0 ? 2 * frameM : undefined, `row ${i} orthoM`);
    assert.equal(stage.fovDeg, undefined, `row ${i}: the vertical field comes from the host`);
  }
});

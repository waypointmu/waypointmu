// The timings shown in the status bar (src/perfStore.ts).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { HISTORY, HISTORY_GAP_MS, fmtMs, perfKey, perfSummary, perfTooltip, usePerf } from '../src/perfStore.ts';

const entry = (key, extra = {}) => ({ key, kind: 'mud3de', label: 'ship.mud3de', parts: [{ name: 'load', ms: 12, show: true }, { name: 'draw', ms: 5.55, show: true }, { name: 'encode', ms: 9 }], facts: ['4,019 faces'], ...extra });

test('milliseconds are written short', () => {
  assert.equal(fmtMs(0.123), '0.1 ms');
  assert.equal(fmtMs(5.55), '5.6 ms');
  assert.equal(fmtMs(12.4), '12 ms');
  assert.equal(fmtMs(1500), '1.5 s');
  assert.equal(fmtMs(NaN), '? ms');
});

test('the summary shows the parts marked, in order, else the first two', () => {
  const e = { ...entry('k'), id: 1, at: 0 };
  assert.equal(perfSummary(e), 'load 12 ms · draw 5.6 ms');
  assert.equal(perfSummary({ ...e, parts: [{ name: 'a', ms: 1 }, { name: 'b', ms: 2 }, { name: 'c', ms: 3 }] }), 'a 1 ms · b 2 ms');
});

test('the latest measurement is kept for each tab, and the history is bounded and newest first', () => {
  usePerf.setState({ history: [], latest: {} });
  const a = perfKey('/p', 'a.mud3de');
  const b = perfKey('/p', 'b.png');
  usePerf.getState().record(entry(a), 1_000_000);
  usePerf.getState().record(entry(b, { kind: 'image', label: 'b.png' }), 1_000_000 + 10);
  assert.deepEqual(Object.keys(usePerf.getState().latest).sort(), [a, b].sort());
  assert.equal(usePerf.getState().history[0].label, 'b.png');
  for (let i = 0; i < HISTORY + 10; i += 1) usePerf.getState().record(entry(`${a}${i}`), 2_000_000 + i * (HISTORY_GAP_MS + 1));
  assert.equal(usePerf.getState().history.length, HISTORY);
});

test('a tab measured again at once replaces its entry instead of filling the history', () => {
  usePerf.setState({ history: [], latest: {} });
  const k = perfKey('/p', 'turn.mud3de');
  const t = 5_000_000;
  usePerf.getState().record(entry(k, { parts: [{ name: 'draw', ms: 5, show: true }] }), t);
  for (let i = 1; i <= 30; i += 1) usePerf.getState().record(entry(k, { parts: [{ name: 'draw', ms: 5 + i, show: true }] }), t + i * 16);
  const s = usePerf.getState();
  assert.equal(s.history.length, 1);
  assert.equal(s.history[0].parts[0].ms, 35);
  assert.equal(s.latest[k].parts[0].ms, 35);
});

test('the tooltip gives the breakdown and the recent list', () => {
  const e = { ...entry('k'), id: 1, at: 0 };
  const tip = perfTooltip(e, [e]);
  assert.match(tip, /ship\.mud3de \(mud3de\)/);
  assert.match(tip, /encode: 9 ms/);
  assert.match(tip, /4,019 faces/);
  assert.match(tip, /Last 1:/);
  assert.equal(perfTooltip(undefined, []), 'Nothing measured yet');
});

test('forgetting a tab removes its measurements', () => {
  usePerf.setState({ history: [], latest: {} });
  const k = perfKey('/p', 'x.txt');
  usePerf.getState().record(entry(k, { kind: 'text' }), 9_000_000);
  usePerf.getState().forget(k);
  assert.equal(usePerf.getState().latest[k], undefined);
  assert.equal(usePerf.getState().history.length, 0);
});

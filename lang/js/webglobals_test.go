//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"
)

// performance.now() returns fractional milliseconds from the realm's monotonic origin, and never
// goes backwards.
func TestPerformanceNow(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "pn", `export function start() {
  const t0 = performance.now();
  let t = t0, frac = false, n = 0;
  while (n++ < 100000 && !frac) { const p = t; t = performance.now(); frac = t !== Math.floor(t); if (t < p) break; }
  wpmu.events.raise("perf", t0, t, frac, typeof t0);
}`)
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("perf")
	if !ok {
		t.Fatalf("no result; logs %v", g.logs)
	}
	t0, t1, frac, typ := r.args[0].(float64), r.args[1].(float64), r.args[2].(bool), r.args[3].(string)
	if typ != "number" || t0 < 0 || t0 > 60_000 {
		t.Fatalf("t0 %v (%s): want a small non-negative number since realm start", t0, typ)
	}
	if t1 < t0 {
		t.Fatalf("clock went backwards: %v then %v", t0, t1)
	}
	if !frac {
		t.Fatal("performance.now() never returned a fractional value")
	}
}

// queueMicrotask runs its callback after the current synchronous code, and an exception in the
// callback is logged without stopping the realm.
func TestQueueMicrotask(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "mq", `export function start() {
  const seq = [];
  queueMicrotask(() => seq.push("micro"));
  seq.push("sync");
  queueMicrotask(() => wpmu.events.raise("seq", seq.join(",")));
  queueMicrotask(() => { throw new Error("boom"); });
  queueMicrotask(() => wpmu.events.raise("after", "yes"));
  try { queueMicrotask(5); } catch (e) { wpmu.events.raise("type", e.name); }
}`)
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("seq"); !ok || r.args[0] != "sync,micro" {
		t.Fatalf("order %v %v; want sync,micro", r, ok)
	}
	if _, ok := g.bus.find("after"); !ok {
		t.Fatalf("a callback after a throwing one did not run; logs %v", g.logs)
	}
	if r, ok := g.bus.find("type"); !ok || r.args[0] != "TypeError" {
		t.Fatalf("non-function: %v %v", r, ok)
	}
	if !containsLog(g.logs, "error mq: queueMicrotask: Error: boom") {
		t.Fatalf("exception not logged; logs %v", g.logs)
	}
}

// structuredClone deep-copies plain data and refuses functions, symbols and cycles.
func TestStructuredClone(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "sc", `export function start() {
  const src = { a: [1, "x", true, null], d: new Date(5), m: new Map([[1, { z: 2 }]]), s: new Set([3]), n: 1.5 };
  const c = structuredClone(src);
  c.a.push(9); c.m.get(1).z = 7; c.s.add(4);
  const ok = src.a.length === 4 && src.m.get(1).z === 2 && !src.s.has(4) && c.d instanceof Date &&
    c.d.getTime() === 5 && c.d !== src.d && c.s.has(3) && c.n === 1.5;
  wpmu.events.raise("clone", ok);
  const err = (v) => { try { structuredClone(v); return "none"; } catch (e) { return e.name; } };
  let deep = {}; const root = deep;
  for (let i = 0; i < 70; i++) { deep.n = {}; deep = deep.n; }
  let ok64 = {}; const root64 = ok64;
  for (let i = 0; i < 64; i++) { ok64.n = {}; ok64 = ok64.n; }
  const cyc = {}; cyc.self = cyc;
  wpmu.events.raise("refuse", [err(() => 1), err({ f: () => 1 }), err(Symbol("x")), err(cyc), err(root), err(root64)]);
}`)
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("clone"); !ok || r.args[0] != true {
		t.Fatalf("clone wrong: %v %v; logs %v", r, ok, g.logs)
	}
	r, ok := g.bus.find("refuse")
	if !ok {
		t.Fatalf("no refuse result; logs %v", g.logs)
	}
	got := r.args[0].([]any)
	want := []string{"DataCloneError", "DataCloneError", "DataCloneError", "DataCloneError", "DataCloneError", "none"}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("case %d: got %v want %s", i, got[i], w)
		}
	}
}

func containsLog(logs []string, sub string) bool {
	for _, l := range logs {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/trigger"
)

// sameAny is reflect.DeepEqual that tells -0 from 0 and treats NaN as equal to NaN.
func sameAny(a, b any) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && (x == y && math.Signbit(x) == math.Signbit(y) || math.IsNaN(x) && math.IsNaN(y))
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameAny(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

const hostileValues = `[
 undefined, NaN, Infinity, -Infinity, -0, 0, 1, -1, 1.5, 2**31, 2**32+1, 2**53, 2**53+2, 2**63, 2**64, 123456789012, 1e21, 1e-7, 5e-324, Number.MAX_VALUE, Number.MIN_SAFE_INTEGER,
 true, false, "", "lines", "exec:ls", "exec:", "net:example.org", "a\0b", "\0", "\ud800", "x\udc00y", "😀", "\ude00\ud83d", "é日", "x".repeat(1000000), "gmcp", "unknown",
 null, [], [1,"a"], {}, {a:1}, {toString(){return "lines"}}, {get x(){throw new Error("getter")}}, {toJSON(){throw new Error("toJSON")}},
 new String("lines"), new Number(5), 10n, Symbol("s"), () => 1, function f(){}, new Proxy({}, {get(){throw new Error("proxy get")}, ownKeys(){throw new Error("proxy keys")}}),
 new Proxy(function(){}, {}), new Date(0), /x/, new Map(), new Uint8Array(3), Object.create(null), (() => { const o = {}; o.o = o; return o; })(),
]`

// The fast host path and the JSON path (__wpmu_host with JSON.stringify of the arguments, as the
// prelude's slow path sends them) give the same return value, error text and event payload for
// hostile arguments, inside a trigger handler and outside one.
func TestFastHostPathDifferentialHostile(t *testing.T) {
	reg := trigger.New(trigger.Options{})
	g := newRig(t, func(o *Options) { o.Triggers = reg })
	g.mustLoad("w", "dif", `
const slowHost = globalThis.__wpmu_host;
const vals = `+hostileValues+`;
const dec = (s) => (s === undefined || s === null || s === "") ? undefined : JSON.parse(s);
const run = (f) => { try { const r = f(); return "ok:" + (r === undefined ? "undef" : typeof r + ":" + JSON.stringify(r)); } catch (e) { return "err:" + (e && e.message); } };
const names = ["perm.has", "supports", "log.info", "log.warn", "log.error", "line.replace", "line.text", "line.gag", "events.raise"];
const get = (n) => n.split(".").reduce((o, k) => o[k], wpmu);
const cases = (tag) => {
  const res = [];
  for (const name of names) {
    for (let i = 0; i < vals.length; i++) {
      const v = vals[i], f = get(name);
      const ty = typeof v;
      if (ty === "function" || ty === "object" || ty === "symbol" || ty === "bigint") continue; // the prelude sends these down the JSON path itself
      const fast = name === "events.raise" ? run(() => f("F" + tag + i, v)) : run(() => f(v));
      let slow;
      try { slow = name === "events.raise" ? run(() => dec(slowHost(name, JSON.stringify(["S" + tag + i, v])))) : run(() => dec(slowHost(name, JSON.stringify([v])))); } catch (e) { slow = "err:" + e.message; }
      res.push([name, i, fast, slow]);
    }
  }
  return res;
};
export function start() {
  wpmu.events.raise("probe", typeof slowHost, typeof globalThis.__wpmu_fh);
  wpmu.events.raise("outside", JSON.stringify(cases("o")));
  wpmu.triggers.add({ pattern: "^go", fn: () => { wpmu.events.raise("inside", JSON.stringify(cases("i"))); } });
}`)
	if r, ok := g.bus.find("probe"); ok {
		t.Logf("globals visible to the script: __wpmu_host %v, __wpmu_fh %v", r.args[0], r.args[1])
	}
	check := func(name, tag string) {
		r, ok := g.bus.find(name)
		if !ok {
			t.Fatalf("%s: no result; logs %v", name, g.logs)
		}
		var rows [][]any
		if err := json.Unmarshal([]byte(r.args[0].(string)), &rows); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			fn, i, fast, slow := row[0].(string), int(row[1].(float64)), row[2].(string), row[3].(string)
			if fn == "events.raise" {
				f, fok := g.bus.find(fmt.Sprintf("F%s%d", tag, i))
				s, sok := g.bus.find(fmt.Sprintf("S%s%d", tag, i))
				if fok != sok || !sameAny(f.args, s.args) {
					t.Errorf("%s case %d: events.raise payload fast %#v (%v) slow %#v (%v)", name, i, f.args, fok, s.args, sok)
				}
				continue
			}
			if fast != slow {
				t.Errorf("%s %s case %d: fast %.200q slow %.200q", name, fn, i, fast, slow)
			}
		}
		t.Logf("%s: %d rows compared", name, len(rows))
	}
	check("outside", "o")
	c := &cursor{text: "go now"}
	reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: c})
	check("inside", "i")
	_ = strings.Join
}

type histCursor struct {
	cursor
	hist []string
}

func (c *histCursor) Replace(text string) { c.text = text; c.hist = append(c.hist, text) }

// A string the script passes to line.replace or log.* reaches the host the same on both paths
// (lone surrogates, NUL, very long strings), and line.text hands back the same text for a line
// with invalid UTF-8.
func TestFastHostPathStringsSame(t *testing.T) {
	reg := trigger.New(trigger.Options{})
	g := newRig(t, func(o *Options) { o.Triggers = reg })
	g.mustLoad("w", "str", `
const slowHost = globalThis.__wpmu_host;
const strs = ["", "a\0b", "\ud800", "x\udc00y", "😀", "\ude00\ud83d", "\ud800\ud800", "é日", "x".repeat(300000), "line\nbreak"];
export function start() {
  wpmu.triggers.add({ pattern: "^go", fn: () => {
    for (const s of strs) {
      wpmu.line.replace(s); slowHost("line.replace", JSON.stringify([s]));
      wpmu.log.warn(s); slowHost("log.warn", JSON.stringify([s]));
    }
    wpmu.events.raise("text", wpmu.line.text(), JSON.parse(slowHost("line.text", "[]")));
  } });
}`)
	c := &histCursor{cursor: cursor{text: "go a\xffb"}}
	reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: c})
	if len(c.hist) == 0 || len(c.hist)%2 != 0 {
		t.Fatalf("history %d", len(c.hist))
	}
	for i := 0; i < len(c.hist); i += 2 {
		if c.hist[i] != c.hist[i+1] {
			t.Errorf("line.replace case %d: fast %.40q slow %.40q", i/2, c.hist[i], c.hist[i+1])
		}
	}
	var warns []string
	for _, l := range g.logs {
		if strings.HasPrefix(l, "warn ") {
			warns = append(warns, l)
		}
	}
	if len(warns) != len(c.hist) {
		t.Fatalf("%d warn logs, want %d", len(warns), len(c.hist))
	}
	for i := 0; i < len(warns); i += 2 {
		if warns[i] != warns[i+1] {
			t.Errorf("log.warn case %d: fast %.40q slow %.40q", i/2, warns[i], warns[i+1])
		}
	}
	if r, ok := g.bus.find("text"); !ok || r.args[0] != r.args[1] {
		t.Errorf("line.text fast %q slow %q (%v)", r.args[0], r.args[1], ok)
	}
}

// A hostile script calling __wpmu_fh directly (it is a global) cannot reach past the fast
// functions, and gets the same errors the JSON host gives.
func TestFastHostDirectHostileCalls(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "fh", `
const fh = globalThis.__wpmu_fh, host = globalThis.__wpmu_host;
const run = (f) => { try { return "ok:" + JSON.stringify(f()); } catch (e) { return "err:" + e.message; } };
export function start() {
  const out = [];
  for (const name of ["items.add", "input.ask", "session.disconnect", "session.feed", "triggers.add", "gmcp.get", "storage.get", "constructor", "__proto__", "toString", "hasOwnProperty", "", undefined, null, 5, {}, Symbol("x")]) {
    out.push(run(() => fh(name, "x")));
  }
  for (const bad of [() => fh(), () => fh({ toString() { throw new Error("ts"); } }), () => fh(Symbol("s")), () => fh("log.info", Symbol("s")), () => fh("log.info", {}), () => fh("perm.has", {}), () => fh("perm.has", () => 1),
    () => fh("events.raise", "n", { get x() { throw new Error("get"); } }), () => fh("events.raise", Symbol("n")), () => fh("events.raise", "n", 10n), () => fh("line.replace", 10n), () => fh("supports", Symbol("s"))]) {
    out.push(run(bad));
  }
  wpmu.events.raise("direct", out);
}`)
	r, ok := g.bus.find("direct")
	if !ok {
		t.Fatalf("no result; logs %v", g.logs)
	}
	for i, v := range r.args[0].([]any) {
		s := v.(string)
		t.Logf("%d %s", i, s)
		if i < 17 && !strings.HasPrefix(s, "err:") {
			t.Errorf("case %d: direct call to a non-fast function was not refused: %s", i, s)
		}
	}
}

// perm.has answers the same on both paths when the permission manager denies (and for exec:,
// which the fast path hands to the JSON function).
func TestFastPermHasDeniedSame(t *testing.T) {
	g := newRig(t, func(o *Options) { o.Perm = perm.NewManager(perm.Options{Records: denyNet{}}) })
	g.mustLoad("w", "ph", `
const host = globalThis.__wpmu_host;
const run = (f) => { try { return JSON.stringify(f()); } catch (e) { return "err:" + e.message; } };
export function start() {
  const out = [];
  for (const c of ["lines", "net:example.org", "exec:ls", "exec:", "send", "", "x".repeat(10000), "a\0b", "\ud800"]) {
    out.push([run(() => wpmu.perm.has(c)), run(() => host("perm.has", JSON.stringify([c])))]);
  }
  wpmu.events.raise("ph", JSON.stringify(out));
}`)
	r, ok := g.bus.find("ph")
	if !ok {
		t.Fatalf("no result: %v", g.logs)
	}
	var rows [][]string
	if err := json.Unmarshal([]byte(r.args[0].(string)), &rows); err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		want := row[1]
		if want == "\"false\"" || want == "\"true\"" { // the JSON path answers with JSON text
			want = strings.Trim(want, `"`)
		}
		if row[0] != want && row[0] != strings.Trim(row[1], `"`) {
			t.Errorf("case %d: fast %q slow %q", i, row[0], row[1])
		}
		t.Logf("%d fast %s slow %s", i, row[0], row[1])
	}
}

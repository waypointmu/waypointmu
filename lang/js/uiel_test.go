// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

func TestWpmuUIElFromJS(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("w", "vitals", `
const el = wpmu.ui.el;
el.create("vbox", "side", {x: "-25%", width: "25%", height: "100%"});
el.create("gauge", "hp", {parent: "side", value: 30, max: 120, meta: {colours: ["green", "red"]}});
const events = [];
el.on("hp", "change", (ev) => { events.push(ev.props.join(",")); wpmu.events.raise("ev", ev.props.join(",")); });
el.batch(() => { el.set("hp", {value: 60}); el.set("hp", {max: 240}); });
let taken = "";
try { el.create("label", "hp", {}); } catch (e) { taken = e.message; }
const g = el.layout("hp", "tui80");
wpmu.events.raise("out", el.find("vbox > gauge"), el.get("hp", "frac"), g.col, g.cols, el.field("hp", "meta", ["colours", 1]),
  taken, el.kinds().length > 0, events.length);
`)
	var out []any
	var evs []string
	for _, r := range u.bus.got {
		switch r.name {
		case "out":
			out = r.args
		case "ev":
			evs = append(evs, r.args[0].(string))
		}
	}
	if len(out) != 8 {
		t.Fatalf("out: %v (logs %v)", out, u.logs)
	}
	if f := out[0].([]any); len(f) != 1 || f[0] != "hp" {
		t.Fatalf("find: %v", out[0])
	}
	if out[1] != 0.25 || out[2] != 60.0 || out[3] != 20.0 || out[4] != "red" {
		t.Fatalf("frac, layout, field: %v", out)
	}
	if out[5] == "" || out[6] != true || out[7] != 0.0 {
		t.Fatalf("taken name, kinds, handler deferred: %v", out)
	}
	if len(evs) != 1 || evs[0] != "max,value" {
		t.Fatalf("one change event for the batch, on the next turn: %v", evs)
	}
	// the same Go object: a change from Go reaches the JS handler too
	els := u.rs.o.WM("w").Elements()
	if v, _ := els.Prop("engine", "hp", "value"); v != 60.0 {
		t.Fatalf("value seen from Go: %v", v)
	}
	els.Set("engine", "hp", map[string]ui.Value{"value": 1})
	u.loop.RunUntilIdle()
	if n := len(u.bus.got); n == 0 {
		t.Fatal("nothing raised")
	}
	got := 0
	for _, r := range u.bus.got {
		if r.name == "ev" {
			got++
		}
	}
	if got != 2 {
		t.Fatalf("handler after a Go change: %d", got)
	}
	// the package unloading removes its elements and subscriptions
	realm, _ := u.rs.World("w").Realm("vitals")
	realm.Close()
	u.loop.RunUntilIdle()
	if _, ok := els.Exists("hp"); ok {
		t.Fatal("the package's elements outlived it")
	}
}

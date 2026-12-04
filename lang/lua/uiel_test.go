// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

func TestWpmuUIEl(t *testing.T) {
	r, h := newRT(t, Options{})
	if res := r.Inspect("w1", "select(2, wpmu.ui.el.kinds())"); res.Error != nil || res.Values[0].Text == "nil" {
		t.Fatalf("without a client: %+v", res)
	}
	trees := ui.NewTrees(ui.Options{})
	m, err := wm.New(wm.Options{Trees: trees, Session: "w1"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	r.SetWM(func(string) *wm.WM { return m })
	if res := r.Inspect("w1", `
local el = wpmu.ui.el
local kinds = el.kinds()
nkinds = #kinds
assert(el.create("vbox", "side", {x = "-25%", width = "25%", height = "100%"}) == "side")
assert(el.create("Gauge", "hp", {parent = "side", value = 30, max = 100, text = "{pct}%", meta = {colours = {"green", "red"}}}))
assert(el.create("gauge", "mp", {parent = "side"}))
bad, why = el.create("label", "hp", {})
events = {}
el.on("hp", "change", function(ev) events[#events + 1] = table.concat(ev.props or {}, ",") end)
el.batch(function()
  el.set("hp", {value = 50})
  el.set("hp", {max = 200})
end)
found = el.find("vbox > gauge")
geo = el.layout("hp")
colour = el.field("hp", "meta", {"colours", 2})
el.set_field("hp", "meta", "blue", "colours.3")
fields = el.fields("hp")
props = el.props("hp")
at = el.elements_at(700, 10)
`); res.Error != nil {
		t.Fatalf("setup: %+v", res.Error)
	}
	ev := func(code string) string {
		t.Helper()
		res := r.Inspect("w1", code)
		if res.Error != nil || len(res.Values) == 0 {
			t.Fatalf("%s: %+v", code, res)
		}
		return res.Values[0].Text
	}
	if n := ev("nkinds"); n == "0" {
		t.Fatal("no kinds")
	}
	if ev("bad") != "nil" || ev("why") == "nil" {
		t.Fatalf("a taken name: %s %s", ev("bad"), ev("why"))
	}
	if ev("#found") != "2" || ev("found[1]") != `"hp"` {
		t.Fatalf("find: %s", ev("found[1]"))
	}
	if ev("geo.x") != "600" || ev("geo.width") != "200" {
		t.Fatalf("layout: %s %s", ev("geo.x"), ev("geo.width"))
	}
	if ev("colour") != `"red"` || ev("fields.meta.value.colours[3]") != `"blue"` || ev("fields.meta.lang") != `"lua"` {
		t.Fatalf("fields: %s %s", ev("colour"), ev("fields.meta.value.colours[3]"))
	}
	if ev("props.frac") != "0.25" {
		t.Fatalf("frac: %s", ev("props.frac"))
	}
	if ev("at[1]") != `"hp"` || ev("at[2]") != `"side"` {
		t.Fatalf("elements at: %s %s", ev("at[1]"), ev("at[2]"))
	}
	// handlers run on the next loop turn, once per batch
	if ev("#events") != "0" {
		t.Fatal("a handler ran inside the call")
	}
	h.advance(time.Millisecond)
	if ev("#events") != "2" || ev("events[1]") != `"max,value"` {
		t.Fatalf("events: %s %s", ev("#events"), ev("events[1]"))
	}
	// the elements are the same objects for every language: Go sees what Lua made
	if v, _ := m.Elements().Prop(wm.UserScripts, "hp", "value"); v != 50.0 {
		t.Fatalf("hp value from Go: %v", v)
	}
	// unloading a script drops its subscriptions (the elements stay: Go owns them)
	mustLoad(t, r, `wpmu.ui.el.on("hp", "change", function(ev) if ev.props then wpmu.ui.el.set_field("hp", "count", (wpmu.ui.el.field("hp", "count") or 0) + 1) end end)`)
	count := func() any { v, _, _ := m.Elements().Field(wm.UserScripts, "hp", "count", nil); return v }
	m.Elements().Set(wm.UserScripts, "hp", map[string]ui.Value{"value": 2})
	h.advance(time.Millisecond)
	if count() != 1.0 {
		t.Fatalf("the script's handler: %v", count())
	}
	r.Unload("t")
	m.Elements().Set(wm.UserScripts, "hp", map[string]ui.Value{"value": 1})
	h.advance(time.Millisecond)
	if count() != 1.0 {
		t.Fatalf("a handler outlived its script: %v", count())
	}
	if _, ok := m.Elements().Exists("hp"); !ok {
		t.Fatal("hp went with the script")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// luaGot runs code and returns what it passed to wpmu.log (the last line).
func luaGot(t *testing.T, r *Runtime, h *fakeHost, code string) string {
	t.Helper()
	before := len(strings.Split(h.logText(), "\n"))
	if err := r.Exec("w", code); err != nil {
		t.Fatalf("%s: %v", code, err)
	}
	lines := strings.Split(strings.TrimRight(h.logText(), "\n"), "\n")
	if len(lines) < before {
		t.Fatalf("no output for %s", code)
	}
	return lines[len(lines)-1]
}

func TestSlotLuaButtons(t *testing.T) {
	r, h := newRT(t, Options{Front: "gui"})
	var notes []string
	r.opts.OnSlots = func(w string) { notes = append(notes, w) }
	got := luaGot(t, r, h, `
ran = ""
local ok, err = wpmu.ui.bar.set("exits", {title = "Exits", order = 2, items = {
  {id = "n", label = "North\7", hint = "go north", primary = true, run = function() ran = ran .. "n" end},
  {id = "s", label = "South", disabled = true, run = function() ran = ran .. "s" end}}})
wpmu.log(tostring(ok) .. " " .. tostring(err))`)
	if got != "true nil" {
		t.Fatal(got)
	}
	bars := r.Slots("w")
	if len(bars) != 1 || bars[0].Title != "Exits" || bars[0].Items[0].Label != "North" || !bars[0].Items[0].Primary ||
		!bars[0].Items[1].Disabled || bars[0].Package != "console" || bars[0].Slot != "input.above" {
		t.Fatalf("bars %+v", bars)
	}
	if len(r.Slots("other")) != 0 || len(notes) != 1 || notes[0] != "w" {
		t.Fatalf("other world / notices %v", notes)
	}
	if got := luaGot(t, r, h, `wpmu.log(#wpmu.ui.bar.list() .. ":" .. #wpmu.ui.bar.list()[1].items)`); got != "1:2" {
		t.Fatal(got)
	}
	if err := r.RunSlot("w", "console", "input.above", "exits", "n"); err != nil {
		t.Fatal(err)
	}
	if got := luaGot(t, r, h, `wpmu.log(ran)`); got != "n" {
		t.Fatalf("click ran %q", got)
	}
	for _, item := range []string{"s", "x"} {
		if r.RunSlot("w", "console", "input.above", "exits", item) == nil {
			t.Errorf("button %s ran", item)
		}
	}
	if r.RunSlot("other", "console", "input.above", "exits", "n") == nil {
		t.Error("other world ran")
	}
	// a click that fails reports it
	luaGot(t, r, h, `wpmu.ui.bar.set("bad", {items = {{id = "a", label = "A", run = function() error("boom") end}}}) wpmu.log("x")`)
	if err := r.RunSlot("w", "console", "input.above", "bad", "a"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("callback error %v", err)
	}
	// validation: every refusal is nil and a message, none changes the entries
	for _, bad := range []string{
		`"x y", {items = {}}`, `"x", {}`, `"x", {items = {{id = "a", label = "A"}}}`,
		`"x", {items = {{id = "a", label = "", run = function() end}}}`,
		`"x", {items = {{id = "a", label = "` + strings.Repeat("w", 25) + `", run = function() end}}}`,
		`"x", {items = {{id = "a", label = "A", run = function() end}, {id = "a", label = "B", run = function() end}}}`,
		`"x", {order = "high", items = {}}`,
	} {
		if got := luaGot(t, r, h, `local ok, err = wpmu.ui.bar.set(`+bad+`) wpmu.log(tostring(ok) .. " " .. tostring(err))`); !strings.HasPrefix(got, "nil ") || got == "nil nil" {
			t.Errorf("%s: %s", bad, got)
		}
	}
	// remove, and a removal that finds nothing
	if got := luaGot(t, r, h, `wpmu.log(tostring(wpmu.ui.bar.remove("bad")) .. tostring(wpmu.ui.bar.remove("bad")))`); got != "truefalse" {
		t.Fatal(got)
	}
	// a script's entries go with it
	r.Unload("console")
	if len(r.Slots("w")) != 0 {
		t.Fatal("entries kept after the script went")
	}
}

func TestSlotLuaLayoutAndBindings(t *testing.T) {
	r, h := newRT(t, Options{Front: "gui"})
	luaGot(t, r, h, `
clicks = ""
wpmu.ui.slot.set("status.left", "hp", {layout = "<hbox><label text='HP {hp}'/><button id='heal' text='Heal'/></hbox>",
  bindings = {hp = 10}, onEvent = function(ev) clicks = clicks .. ev.id .. ":" .. ev.event end})
wpmu.log("x")`)
	e := r.Slots("w")
	if len(e) != 1 || e[0].Layout == nil || e[0].Layout.T != "hbox" || e[0].Bindings["hp"] != float64(10) {
		t.Fatalf("%+v", e)
	}
	// bindings alone update the entry and keep its callback
	luaGot(t, r, h, `wpmu.ui.slot.set("status.left", "hp", {bindings = {hp = 7}}) wpmu.log("x")`)
	e = r.Slots("w")
	if len(e) != 1 || e[0].Bindings["hp"] != float64(7) || e[0].Layout == nil {
		t.Fatalf("%+v", e)
	}
	if err := r.RunSlot("w", "console", "status.left", "hp", "heal"); err != nil {
		t.Fatal(err)
	}
	if got := luaGot(t, r, h, `wpmu.log(clicks)`); got != "heal:click" {
		t.Fatal(got)
	}
	if r.RunSlot("w", "console", "status.left", "hp", "nope") == nil {
		t.Fatal("an unknown layout button ran")
	}
	// a layout with buttons needs onEvent; one that names an unknown element is refused
	for _, bad := range []string{`{layout = "<button id='a' text='A'/>"}`, `{layout = "<script/>"}`, `{layout = "<hbox/>", items = {}}`} {
		if got := luaGot(t, r, h, `local ok, err = wpmu.ui.slot.set("status.left", "z", `+bad+`) wpmu.log(tostring(ok))`); got != "nil" {
			t.Errorf("%s accepted", bad)
		}
	}
	// the entries limit per package per slot
	for i := 0; i < 5; i++ {
		got := luaGot(t, r, h, `wpmu.log(tostring(wpmu.ui.slot.set("header.right", "e`+string(rune('a'+i))+`", {items = {}})))`)
		if (i < 4) != (got == "true") {
			t.Errorf("entry %d: %s", i, got)
		}
	}
}

func TestSlotLuaNotAvailableAndWorld(t *testing.T) {
	r, h := newRT(t, Options{Front: "tui"})
	if got := luaGot(t, r, h, `wpmu.log(#wpmu.ui.slot.slots())`); got != "0" {
		t.Fatal(got)
	}
	got := luaGot(t, r, h, `local ok, err = wpmu.ui.slot.set("input.above", "a", {items = {}}) wpmu.log(tostring(ok) .. " " .. err)`)
	if !strings.HasPrefix(got, "nil ") || !strings.Contains(got, "not available") {
		t.Fatal(got)
	}
	r2, h2 := newRT(t, Options{Front: "gui"})
	if got := luaGot(t, r2, h2, `wpmu.log(table.concat(wpmu.ui.slot.slots(), ","))`); got != "input.above,input.below,status.left,status.right,header.right" {
		t.Fatal(got)
	}
	got = luaGot(t, r2, h2, `local ok, err = wpmu.ui.bar.set("a", {items = {}}, {world = "elsewhere"}) wpmu.log(tostring(ok) .. " " .. err)`)
	if !strings.Contains(got, "own world only") {
		t.Fatal(got)
	}
	if got := luaGot(t, r2, h2, `wpmu.log(tostring(wpmu.ui.bar.set("a", {items = {}}, {world = "w"})))`); got != "true" {
		t.Fatal(got)
	}
}

type fakeWidgets struct {
	switched []string
	rules    string
}

func (f *fakeWidgets) WidgetList(world string) ([]WidgetInfo, error) {
	if world == "bad" {
		return nil, errors.New("nope")
	}
	return []WidgetInfo{{ID: "map", Name: "Map", BuiltIn: true, Installed: true, On: true, Rules: "always"}}, nil
}

func (f *fakeWidgets) WidgetSwitch(world, id string, on bool) error {
	f.switched = append(f.switched, world+"/"+id+"/"+map[bool]string{true: "on", false: "off"}[on])
	return nil
}

func (f *fakeWidgets) WidgetRules(id string) (json.RawMessage, error) {
	if id != "map" {
		return nil, errors.New("no widget " + id)
	}
	return json.RawMessage(f.rules), nil
}

func (f *fakeWidgets) WidgetSetRules(id string, raw json.RawMessage) error { return nil }

func TestWidgetsLua(t *testing.T) {
	fw := &fakeWidgets{rules: `{"when":{"kind":"oob","values":["room"]},"never":null}`}
	r, h := newRT(t, Options{Widgets: fw})
	if got := luaGot(t, r, h, `local l = wpmu.widgets.list() wpmu.log(#l .. " " .. l[1].id .. " " .. l[1].name .. " " .. tostring(l[1].builtIn) .. " " .. tostring(l[1].on) .. " " .. l[1].rules)`); got != "1 map Map true true always" {
		t.Fatal(got)
	}
	if got := luaGot(t, r, h, `wpmu.log(tostring(wpmu.widgets.set("w", "MAP", false)) .. tostring(wpmu.widgets.set(nil, "map", true)))`); got != "truetrue" || len(fw.switched) != 2 || fw.switched[0] != "w/map/off" || fw.switched[1] != "w/map/on" {
		t.Fatalf("%s %v", got, fw.switched)
	}
	if got := luaGot(t, r, h, `local x = wpmu.widgets.rules.get("map") wpmu.log(x.when.kind .. x.when.values[1] .. tostring(x.never))`); got != "oobroomnil" {
		t.Fatal(got)
	}
	// errors: nil and a message, the same wording as JS
	for code, want := range map[string]string{
		`wpmu.widgets.list({world = "elsewhere"})`:   "own world only",
		`wpmu.widgets.set("elsewhere", "map", true)`: "own world only",
		`wpmu.widgets.set("w", "", true)`:            "a widget id expected",
		`wpmu.widgets.set("w", "map")`:               "widgets.set(world, id, on) expected",
		`wpmu.widgets.rules.get("nothing")`:          "no widget nothing",
		`wpmu.widgets.rules.set("map", {})`:          "only client-level extensions change a widget's rules",
	} {
		if got := luaGot(t, r, h, `local ok, err = `+code+` wpmu.log(tostring(ok) .. " " .. tostring(err))`); !strings.HasPrefix(got, "nil ") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", code, got)
		}
	}
	r2, h2 := newRT(t, Options{})
	if got := luaGot(t, r2, h2, `local ok, err = wpmu.widgets.list() wpmu.log(tostring(ok) .. " " .. err)`); got != "nil widgets are not available in this client" {
		t.Fatal(got)
	}
}

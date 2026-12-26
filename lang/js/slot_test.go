//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/perm"
)

// barRig is a client rig with a world package of alpha that may use bars.
func barRig(t *testing.T, front string, caps ...perm.Capability) (*clientRig, *Realm, *[]string) {
	c := newClientRig(t)
	c.rs.o.Front = front
	notes := &[]string{}
	c.rs.o.OnSlots = func(w string) { *notes = append(*notes, w) }
	p := perm.Principal{Kind: perm.WorldPkg, ID: "exits", World: "alpha"}
	c.pm.SetManifest(p, caps)
	for _, k := range caps {
		if err := c.pm.Grant(p, k, true); err != nil {
			t.Fatal(err)
		}
	}
	var realm *Realm
	c.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": `export function start() {}`}, Entry: "main.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		realm = r
	})
	c.loop.RunUntilIdle()
	return c, realm, notes
}

func TestSlotAPI(t *testing.T) {
	c, r, notes := barRig(t, "gui", perm.UIBar)
	got := c.run(r, `wpmu.ui.bar.set("exits", {title: "Exits", order: 2, items: [
  {id: "n", label: "North\u0007", hint: "go north", primary: true, run: () => wpmu.events.raise("ran", "n")},
  {id: "s", label: "South", disabled: true, run: () => wpmu.events.raise("ran", "s")}]})`)
	if got != "null" {
		t.Fatal(got)
	}
	bars := c.rs.Slots("alpha")
	if len(bars) != 1 || bars[0].Title != "Exits" || bars[0].Items[0].Label != "North" || !bars[0].Items[0].Primary || !bars[0].Items[1].Disabled || bars[0].Package != "exits" {
		t.Fatalf("bars %+v", bars)
	}
	if len(c.rs.Slots("beta")) != 0 || len(*notes) != 1 || (*notes)[0] != "alpha" {
		t.Fatalf("other world / notices %v", *notes)
	}
	if got := c.run(r, `wpmu.ui.bar.list().map(b => b.id + ":" + b.items.length)`); got != `["exits:2"]` {
		t.Fatal(got)
	}
	// a click runs the callback; a disabled button and an unknown one do not
	c.bus.got = nil
	if err := c.rs.RunSlot("alpha", "exits", "input.above", "exits", "n"); err != nil {
		t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	if g, ok := c.bus.find("ran"); !ok || g.args[0] != "n" {
		t.Fatalf("click: %v %v", ok, g)
	}
	if c.rs.RunSlot("alpha", "exits", "input.above", "exits", "s") == nil || c.rs.RunSlot("alpha", "exits", "input.above", "exits", "x") == nil || c.rs.RunSlot("beta", "exits", "input.above", "exits", "n") == nil {
		t.Fatal("a disabled, unknown or other-world button ran")
	}
	// validation
	for _, bad := range []string{
		`"x y", {items: []}`, `"x", {}`, `"x", {items: [{id: "a", label: "A"}]}`,
		`"x", {items: [{id: "a", label: "", run() {}}]}`,
		`"x", {items: [{id: "a", label: "` + strings.Repeat("w", 25) + `", run() {}}]}`,
		`"x", {items: [{id: "a", label: "A", run() {}}, {id: "a", label: "B", run() {}}]}`,
		`"x", {order: "high", items: []}`,
	} {
		if got := c.run(r, `wpmu.ui.bar.set(`+bad+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", bad, got)
		}
	}
	if got := c.run(r, `wpmu.ui.bar.set("x", {items: Array.from({length: 65}, (_, i) => ({id: "i" + i, label: "L", run() {}}))})`); !strings.HasPrefix(got, "error") {
		t.Errorf("65 items: %s", got)
	}
	if got := c.run(r, `wpmu.ui.bar.set("x", {items: Array.from({length: 64}, (_, i) => ({id: "i" + i, label: "L", run() {}}))})`); got != "null" {
		t.Errorf("64 items: %s", got)
	}
	for _, id := range []string{"b3", "b4"} {
		if got := c.run(r, `wpmu.ui.bar.set("`+id+`", {items: []})`); got != "null" {
			t.Fatal(got)
		}
	}
	if got := c.run(r, `wpmu.ui.bar.set("b5", {items: []})`); !strings.Contains(got, "entries in a slot") {
		t.Fatalf("a fifth bar: %s", got)
	}
	if got := c.run(r, `wpmu.ui.bar.set("exits", {items: []})`); got != "null" { // replacing is fine at the limit
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.ui.bar.set("exits", {items: []}, {world: "beta"})`); !strings.Contains(got, "own world only") {
		t.Fatalf("another world: %s", got)
	}
	if got := c.run(r, `wpmu.ui.bar.remove("x")`); got != "true" {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.ui.bar.remove("x")`); got != "false" {
		t.Fatal(got)
	}
	r.Close()
	if len(c.rs.Slots("alpha")) != 0 {
		t.Fatal("bars outlived their package")
	}
}

func TestSlotPermissionAndFront(t *testing.T) {
	c, none, _ := barRig(t, "gui")
	c.pm.SetManifest(perm.Principal{Kind: perm.WorldPkg, ID: "exits", World: "alpha"}, nil)
	c.answer = perm.DenyAnswer
	if got := c.run(none, `wpmu.ui.bar.set("a", {items: []})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:bar: %s", got)
	}
	for _, front := range []string{"tui", "mobile"} {
		c, r, notes := barRig(t, front, perm.UIBar)
		if got := c.run(r, `wpmu.ui.bar.set("a", {items: [{id: "a", label: "A", run() {}}]})`); !strings.Contains(got, "not available on this front end") {
			t.Fatalf("%s: %s", front, got)
		}
		if len(*notes) != 0 || len(c.rs.Slots("alpha")) != 0 {
			t.Fatalf("%s kept a bar", front)
		}
		if got := c.run(r, `wpmu.ui.bar.list()`); got != "[]" {
			t.Fatalf("%s list: %s", front, got)
		}
	}
}

// A client-level extension names the world and needs ui:worlds; its bars are that world's.
func TestSlotClientLevel(t *testing.T) {
	c := newClientRig(t)
	c.rs.o.Front = "gui"
	c.rs.o.Worlds = &fakeBook{worlds: []WorldRef{{Name: "alpha", ID: "1"}}, ext: map[string]map[string]any{"alpha": {}}}
	r := c.extension(true, "c/waypointmu/quick", `export function start() {}`, perm.UIBar, perm.UIWorlds)
	if got := c.run(r, `wpmu.ui.bar.set("q", {items: []})`); !strings.Contains(got, "names the world") {
		t.Fatalf("no world: %s", got)
	}
	if got := c.run(r, `wpmu.ui.bar.set("q", {items: [{id: "a", label: "A", run: () => wpmu.events.raise("ran", "a")}]}, {world: "alpha"})`); got != "null" {
		t.Fatal(got)
	}
	if b := c.rs.Slots("alpha"); len(b) != 1 || b[0].Package != "c/waypointmu/quick" {
		t.Fatalf("%+v", b)
	}
	if err := c.rs.RunSlot("alpha", "c/waypointmu/quick", "input.above", "q", "a"); err != nil {
		t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	if _, ok := c.bus.find("ran"); !ok {
		t.Fatal("not run")
	}
	only := c.extension(true, "c/waypointmu/onlybar", `export function start() {}`, perm.UIBar)
	if got := c.run(only, `wpmu.ui.bar.set("q", {items: []}, {world: "alpha"})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:worlds: %s", got)
	}
}

// set is rate limited to about ten notices a second per world; the newest content wins, and a
// timer-driven set never clicks anything.
func TestSlotCoalesce(t *testing.T) {
	c, r, notes := barRig(t, "gui", perm.UIBar)
	for i := 0; i < 5; i++ {
		c.run(r, `wpmu.ui.bar.set("b", {title: "t`+string(rune('0'+i))+`", items: [{id: "a", label: "A", run() { wpmu.events.raise("ran", "x"); }}]})`)
	}
	if len(*notes) != 1 {
		t.Fatalf("first set should notify at once, the rest wait: %v", *notes)
	}
	c.clk.Advance(150 * time.Millisecond)
	c.loop.RunUntilIdle()
	if len(*notes) != 2 {
		t.Fatalf("coalesced notices: %v", *notes)
	}
	if b := c.rs.Slots("alpha"); b[0].Title != "t4" {
		t.Fatalf("not the newest: %+v", b)
	}
	if _, ok := c.bus.find("ran"); ok {
		t.Fatal("set ran a button")
	}
}

func TestSlotsAndLayouts(t *testing.T) {
	c, r, _ := barRig(t, "gui", perm.UISlot)
	if got := c.run(r, `wpmu.ui.slot.slots()`); got != `["input.above","input.below","status.left","status.right","header.right"]` {
		t.Fatal(got)
	}
	btn := `{items: [{id: "a", label: "A", run() {}}]}`
	for _, slot := range []string{"input.above", "input.below", "status.left", "status.right", "header.right"} {
		if got := c.run(r, `wpmu.ui.slot.set("`+slot+`", "x", `+btn+`)`); got != "null" {
			t.Fatalf("%s: %s", slot, got)
		}
	}
	for _, bad := range []string{"nowhere", "overlay", "window[textport].overlay"} {
		if got := c.run(r, `wpmu.ui.slot.set("`+bad+`", "x", `+btn+`)`); !strings.Contains(got, "no slot") {
			t.Fatalf("%s: %s", bad, got)
		}
	}
	if n := len(c.rs.Slots("alpha")); n != 5 {
		t.Fatalf("%d entries", n)
	}
	if got := c.run(r, `wpmu.ui.bar.list().map(b => b.slot)`); got != `["input.above"]` {
		t.Fatal(got)
	}
	lay := `<hbox gap="1"><label text="HP {hp}"/><gauge value="{hp}" max="100" tone="bad"/><button id="heal" text="Heal"/></hbox>`
	if got := c.run(r, "wpmu.ui.slot.set('status.left', 'hp', {layout: `"+lay+"`, bindings: {hp: 40}, onEvent: (e) => wpmu.events.raise('ev', e.id + ':' + e.event)})"); got != "null" {
		t.Fatal(got)
	}
	var hp *SlotEntry
	for _, e := range c.rs.Slots("alpha") {
		if e.ID == "hp" {
			e := e
			hp = &e
		}
	}
	if hp == nil || hp.Layout == nil || hp.Layout.T != "hbox" || len(hp.Layout.C) != 3 || hp.Bindings["hp"] != 40.0 {
		t.Fatalf("%+v", hp)
	}
	c.run(r, `wpmu.ui.slot.set("status.left", "hp", {bindings: {hp: 90}})`)
	for _, e := range c.rs.Slots("alpha") {
		if e.ID == "hp" && (e.Bindings["hp"] != 90.0 || e.Layout == nil) {
			t.Fatalf("bindings update: %+v", e)
		}
	}
	c.bus.got = nil
	if err := c.rs.RunSlot("alpha", "exits", "status.left", "hp", "heal"); err != nil {
		t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	if g, ok := c.bus.find("ev"); !ok || g.args[0] != "heal:click" {
		t.Fatalf("onEvent: %v %v", ok, g)
	}
	if c.rs.RunSlot("alpha", "exits", "status.left", "hp", "nope") == nil {
		t.Fatal("an unknown layout button ran")
	}
	for _, bad := range []string{
		`<window/>`, `<hbox><input/></hbox>`, `<canvas surface="1"/>`, `<label text="x" onclick="y"/>`, `<image src="http://x/y.png"/>`,
		`<button text="no id"/>`, `<hbox><button id="a" text="A"/><button id="a" text="B"/></hbox>`,
		`<hbox>loose text</hbox>`, `<hbox/><hbox/>`,
		strings.Repeat("<hbox>", 8) + strings.Repeat("</hbox>", 8), `<hbox><label text="x"></hbox>`,
		`<!DOCTYPE x><hbox/>`, `</root><hbox/>`,
	} {
		spec := "{layout: `" + bad + "`, onEvent() {}}"
		if got := c.run(r, `wpmu.ui.slot.set("status.right", "bad", `+spec+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", bad, got)
		}
	}
	if got := c.run(r, "wpmu.ui.slot.set('status.right', 'bad', {layout: `<button id=\"a\" text=\"A\"/>`})"); !strings.Contains(got, "onEvent") {
		t.Errorf("buttons without onEvent: %s", got)
	}
	if got := c.run(r, `wpmu.ui.slot.set("status.right", "bad", {layout: "<hbox/>", items: []})`); !strings.HasPrefix(got, "error") {
		t.Errorf("both forms: %s", got)
	}
	if got := c.run(r, `wpmu.ui.slot.list().length`); got != "6" {
		t.Fatal(got)
	}
	// ui:bar covers only the input.above slot
	c2, r2, _ := barRig(t, "gui", perm.UIBar)
	if got := c2.run(r2, `wpmu.ui.slot.set("input.above", "x", `+btn+`)`); got != "null" {
		t.Fatal(got)
	}
	if got := c2.run(r2, `wpmu.ui.slot.set("status.left", "x", `+btn+`)`); !strings.HasPrefix(got, "error") {
		t.Fatalf("ui:bar in the status bar: %s", got)
	}
}

func TestSlotsNotOnOtherFronts(t *testing.T) {
	c, r, _ := barRig(t, "tui", perm.UISlot)
	if got := c.run(r, `wpmu.ui.slot.slots()`); got != "[]" {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.ui.slot.set("status.left", "x", {items: []})`); !strings.Contains(got, "not available on this front end") {
		t.Fatal(got)
	}
}

func TestSlotItemLook(t *testing.T) {
	c, r, _ := barRig(t, "gui", perm.UIBar)
	got := c.run(r, `wpmu.ui.bar.set("qb", {title: "Quick actions", variant: "pills", caption: "Cobranet", fill: true, density: "compact", height: 28, items: [
  {id: "look", label: "Look", icon: "eye", group: "commands", role: "secondary", hue: "accent", run: () => {}},
  {id: "div1", kind: "divider"},
  {id: "n", label: "N", role: "ghost", hue: "tertiary", active: true, fold: true, run: () => {}},
  {id: "gap", kind: "spacer"},
  {id: "more", label: "Settings", role: "ghost", menu: true, hue: "warn", run: () => {}}]})`)
	if got != "null" {
		t.Fatal(got)
	}
	if e := c.rs.Slots("alpha")[0]; e.Variant != "pills" || e.Caption != "Cobranet" || !e.Fill || e.Density != "compact" || e.Height != 28 {
		t.Fatalf("entry %+v", e)
	}
	it := c.rs.Slots("alpha")[0].Items
	if len(it) != 5 || it[1].Kind != "divider" || it[3].Kind != "spacer" || it[0].Role != "secondary" || it[0].Hue != "accent" || !it[2].Active || !it[2].Fold || !it[4].Menu || it[4].Hue != "warn" {
		t.Fatalf("items %+v", it)
	}
	for _, bad := range []string{
		`{id: "a", label: "A", role: "loud", run: () => {}}`,
		`{id: "a", kind: "wall"}`,
		`{id: "a", label: "A", group: "no way", run: () => {}}`,
		`{id: "Admin's Nexus", label: "A", run: () => {}}`,
	} {
		if got := c.run(r, `wpmu.ui.bar.set("qb2", {items: [`+bad+`]})`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s accepted: %s", bad, got)
		}
	}
}

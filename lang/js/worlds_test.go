//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

type fakeBook struct {
	worlds []WorldRef
	ext    map[string]map[string]any
}

func (f *fakeBook) Worlds() []WorldRef { return f.worlds }
func (f *fakeBook) WorldField(w, k string) (any, error) {
	m, ok := f.ext[w]
	if !ok {
		return nil, errors.New("no world " + w)
	}
	return m[k], nil
}
func (f *fakeBook) SetWorldField(w, k string, v any) error {
	m, ok := f.ext[w]
	if !ok {
		return errors.New("no world " + w)
	}
	if v == nil {
		delete(m, k)
	} else {
		m[k] = v
	}
	return nil
}

func newWorldsRig(t *testing.T) (*clientRig, *fakeBook) {
	book := &fakeBook{worlds: []WorldRef{{Name: "alpha", ID: "1", Group: "g"}, {Name: "beta", ID: "2"}},
		ext: map[string]map[string]any{"alpha": {}, "beta": {}}}
	c := newClientRig(t)
	c.rs.o.Worlds = book
	return c, book
}

func TestWorldFieldsAndList(t *testing.T) {
	c, book := newWorldsRig(t)
	r := c.extension(true, "c/waypointmu/favlayouts", `export function start() {
  wpmu.worlds.fields.register({id: "layout", label: "Use layout", type: "select", help: "h", options: () => ["", "a", {value: "b", label: "Bee"}]});
  wpmu.worlds.fields.register({id: "note", label: "Note", type: "text"});
  wpmu.worlds.fields.register({id: "on", label: "On", type: "toggle"});
}`, perm.UIWorlds)
	fields := c.rs.WorldFields()
	if len(fields) != 3 || fields[0].Key != "c/waypointmu/favlayouts.layout" || fields[0].Options[2].Label != "Bee" || fields[0].Help != "h" {
		t.Fatalf("fields %+v", fields)
	}
	if got := c.run(r, `wpmu.worlds.list().map(w => w.name)`); got != `["alpha","beta"]` {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.worlds.get("BETA").id`); got != `"2"` {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.worlds.get("nope")`); got != "null" {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.worlds.setField("alpha", "layout", "b")`); got != "null" {
		t.Fatal(got)
	}
	if book.ext["alpha"]["c/waypointmu/favlayouts.layout"] != "b" {
		t.Fatalf("stored %v", book.ext)
	}
	if got := c.run(r, `wpmu.worlds.getField("alpha", "layout")`); got != `"b"` {
		t.Fatal(got)
	}
	for _, bad := range []string{`setField("alpha", "on", "yes")`, `setField("alpha", "note", true)`, `setField("alpha", "note", {a: 1})`,
		`setField("alpha", "nope", "x")`, `setField("gone", "note", "x")`, `setField("alpha", "note", "x".repeat(5000))`, `getField("alpha", "other")`} {
		if got := c.run(r, `wpmu.worlds.`+bad); !strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", bad, got)
		}
	}
	if got := c.run(r, `wpmu.worlds.setField("alpha", "layout", null)`); got != "null" || len(book.ext["alpha"]) != 0 {
		t.Fatalf("clear: %s %v", got, book.ext)
	}
	// bad specs
	for _, spec := range []string{`{id: "Bad", label: "x", type: "text"}`, `{id: "x", label: "", type: "text"}`, `{id: "x", label: "x", type: "color"}`,
		`{id: "x", label: "x", type: "select"}`, `{id: "x", label: "x", type: "select", options: [1]}`} {
		if got := c.run(r, `wpmu.worlds.fields.register(`+spec+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", spec, got)
		}
	}
	c.run(r, `wpmu.worlds.fields.unregister("note")`)
	if n := len(c.rs.WorldFields()); n != 2 {
		t.Fatalf("after unregister %d", n)
	}
	r.Close()
	if n := len(c.rs.WorldFields()); n != 0 {
		t.Fatalf("after unload %d", n)
	}
}

// A world says where it connects, and the game's identity is the same whatever the player named it.
func TestWorldsHostPortGame(t *testing.T) {
	c, book := newWorldsRig(t)
	book.worlds = []WorldRef{{Name: "alpha", ID: "1", Host: "Mud.Example.", Port: 4201}, {Name: "my alpha", ID: "2", Host: "mud.example", Port: 4201}, {Name: "bare", ID: "3"}}
	r := c.extension(true, "c/waypointmu/favlayouts", `export function start() {}`, perm.UIWorlds)
	if got := c.run(r, `wpmu.worlds.list().map(w => w.game)`); got != `["mud.example:4201","mud.example:4201",""]` {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.worlds.get("alpha").host + ":" + wpmu.worlds.get("alpha").port`); got != `"Mud.Example.:4201"` {
		t.Fatal(got)
	}
	if GameID(" HOST ", 23) != "host:23" || GameID("", 23) != "" {
		t.Fatal("GameID")
	}
}

func TestWorldsPermissionAndEvents(t *testing.T) {
	c, _ := newWorldsRig(t)
	un := c.extension(false, "third/x", `export function start() {}`, perm.UIWorlds)
	if got := c.run(un, `wpmu.worlds.list()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("unofficial: %s", got)
	}
	if got := c.run(un, `wpmu.events.on("world.connected", () => {})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("unofficial events: %s", got)
	}
	no := c.extension(true, "c/waypointmu/no", `export function start() {}`)
	if got := c.run(no, `wpmu.worlds.list()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("no ui:worlds: %s", got)
	}
	// a world package: never
	wp := perm.Principal{Kind: perm.WorldPkg, ID: "w", World: "alpha", Official: true}
	c.pm.SetManifest(wp, []perm.Capability{perm.UIWorlds})
	var realm *Realm
	c.rs.World("alpha").Load(wp, Package{Files: map[string]string{"main.js": `export function start(){}`}, Entry: "main.js"}, func(r *Realm, err error) { realm = r })
	c.loop.RunUntilIdle()
	if got := c.run(realm, `wpmu.worlds.list()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("world package: %s", got)
	}
	ok := c.extension(true, "c/waypointmu/ok", `export function start() {
  wpmu.events.on("world.connected", (e) => wpmu.events.raise("heard", e.name));
}`, perm.UIWorlds)
	_ = ok
	c.bus.Raise("", "world.connected", map[string]any{"name": "alpha"})
	c.loop.RunUntilIdle()
	if g, found := c.bus.find("heard"); !found || g.args[0] != "alpha" {
		t.Fatalf("event: %v %v", found, g)
	}
}

// A client-level extension owns a brand-menu section: set, replace, run, remove, gone on unload.
func TestMenuSection(t *testing.T) {
	changed := 0
	c := newClientRig(t)
	c.rs.o.OnMenuSections = func() { changed++ }
	r := c.extension(true, "c/waypointmu/favlayouts", `
globalThis.put = (checked) => wpmu.ui.menu.section.set({id: "recent", title: "Recent",
  items: [{id: "night", label: "Night", checked, run: () => wpmu.events.raise("ran", "night")}],
  footer: [{id: "save", label: "Save Layout...", run: () => wpmu.events.raise("ran", "save")}]});
export function start() { put(false); }`, perm.UIClient)
	s := c.rs.MenuSections()
	if len(s) != 1 || s[0].Title != "Recent" || s[0].Items[0].Checked || s[0].Footer[0].Label != "Save Layout..." || changed != 1 {
		t.Fatalf("sections %+v, %d changes", s, changed)
	}
	c.run(r, `put(true)`)
	if s = c.rs.MenuSections(); !s[0].Items[0].Checked || changed != 2 {
		t.Fatalf("replace: %+v", s)
	}
	c.bus.got = nil
	if err := c.rs.RunMenuSection("c/waypointmu/favlayouts", "recent", "save"); err != nil {
		t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	if g, ok := c.bus.find("ran"); !ok || g.args[0] != "save" {
		t.Fatalf("run: %v %v", ok, g)
	}
	if c.rs.RunMenuSection("c/waypointmu/favlayouts", "recent", "nope") == nil {
		t.Fatal("an unknown item ran")
	}
	for _, bad := range []string{`{id: "x", title: ""}`, `{id: "x", title: "T", items: [{id: "a", label: "A"}]}`, `{id: "x", title: "T", items: [{id: "a", label: "A", run() {}}, {id: "a", label: "B", run() {}}]}`} {
		if got := c.run(r, `wpmu.ui.menu.section.set(`+bad+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", bad, got)
		}
	}
	no := c.extension(true, "c/waypointmu/nope", `export function start() {}`)
	if got := c.run(no, `wpmu.ui.menu.section.set({id: "a", title: "T"})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:client: %s", got)
	}
	r.Close()
	if len(c.rs.MenuSections()) != 0 {
		t.Fatal("sections outlived their package")
	}
}

// wpmu.world.gplus: own world for a package, a named world with ui:worlds for the client's own
// extensions, and gplus.changed reaches both.
func TestWorldGPlus(t *testing.T) {
	c, _ := newWorldsRig(t)
	state := map[string]any{"active": true, "layout": "bridge", "views": []map[string]any{{"id": "map", "role": "map"}}}
	c.rs.o.GPlus = func(w string) any {
		if w == "alpha" {
			return state
		}
		return map[string]any{"active": false, "layout": nil, "views": []any{}}
	}
	var realm *Realm
	c.rs.World("alpha").Load(perm.Principal{Kind: perm.WorldPkg, ID: "w", World: "alpha"}, Package{Files: map[string]string{"main.js": `export function start(){
  wpmu.events.on("gplus.changed", (e) => wpmu.events.raise("heard", e.world, e.views.length)); }`}, Entry: "main.js"}, func(r *Realm, err error) { realm = r })
	c.loop.RunUntilIdle()
	if got := c.run(realm, `wpmu.world.gplus()`); got != `{"active":true,"layout":"bridge","views":[{"id":"map","role":"map"}]}` {
		t.Fatal(got)
	}
	if got := c.run(realm, `wpmu.world.gplus("beta")`); !strings.HasPrefix(got, "error") {
		t.Fatalf("another world: %s", got)
	}
	c.bus.Raise("alpha", "gplus.changed", map[string]any{"world": "alpha", "views": []any{1}})
	c.loop.RunUntilIdle()
	if g, ok := c.bus.find("heard"); !ok || g.args[0] != "alpha" {
		t.Fatalf("event: %v %v", ok, g)
	}
	ok := c.extension(true, "c/waypointmu/fav", `export function start() {}`, perm.UIWorlds)
	if got := c.run(ok, `wpmu.world.gplus("beta").active`); got != "false" {
		t.Fatal(got)
	}
	no := c.extension(true, "c/waypointmu/no", `export function start() {}`)
	if got := c.run(no, `wpmu.world.gplus("alpha")`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:worlds: %s", got)
	}
	if got := c.run(no, `wpmu.events.on("gplus.changed", () => {})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("event without ui:worlds: %s", got)
	}
}

// run gets the world in front, and a field's options the world being edited.
func TestWorldHandedToSectionAndOptions(t *testing.T) {
	c := newClientRig(t)
	c.extension(true, "c/waypointmu/front", `export function start() {
wpmu.ui.menu.section.set({id: "s", title: "S", items: [{id: "go", label: "Go", run: (world) => wpmu.events.raise("ran", world)}]});
}`, perm.UIClient)
	c.bus.got = nil
	if err := c.rs.RunMenuSectionIn("c/waypointmu/front", "s", "go", "Discworld"); err != nil {
		t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	if g, ok := c.bus.find("ran"); !ok || g.args[0] != "Discworld" {
		t.Fatalf("run: %v %v", ok, g)
	}
	w, _ := newWorldsRig(t)
	w.extension(true, "c/waypointmu/front", `export function start() {
  wpmu.worlds.fields.register({id: "layout", label: "Layout", type: "select", options: (world) => ["for " + world]});
}`, perm.UIWorlds)
	f := w.rs.WorldFieldsFor("Aardwolf")
	if len(f) != 1 || len(f[0].Options) != 1 || f[0].Options[0].Value != "for Aardwolf" {
		t.Fatalf("fields: %+v", f)
	}
}

// wpmu.world.control: the same rules as wpmu.world.gplus (own world for a package, a named world with
// ui:worlds for the client's own extensions), and the answer is {controller, mine}.
func TestWorldControl(t *testing.T) {
	c, _ := newWorldsRig(t)
	c.rs.o.Control = func(w string) any {
		if w == "alpha" {
			return map[string]any{"controller": "Relay1", "mine": false}
		}
		return map[string]any{"controller": "me", "mine": true}
	}
	var realm *Realm
	c.rs.World("alpha").Load(perm.Principal{Kind: perm.WorldPkg, ID: "w", World: "alpha"}, Package{Files: map[string]string{"main.js": `export function start(){}`}, Entry: "main.js"}, func(r *Realm, err error) { realm = r })
	c.loop.RunUntilIdle()
	if got := c.run(realm, `wpmu.world.control()`); got != `{"controller":"Relay1","mine":false}` {
		t.Fatal(got)
	}
	if got := c.run(realm, `wpmu.world.control("beta")`); !strings.HasPrefix(got, "error") {
		t.Fatalf("another world: %s", got)
	}
	ok := c.extension(true, "c/waypointmu/ctl", `export function start() {}`, perm.UIWorlds)
	if got := c.run(ok, `wpmu.world.control("beta").mine`); got != "true" {
		t.Fatal(got)
	}
	no := c.extension(true, "c/waypointmu/noctl", `export function start() {}`)
	if got := c.run(no, `wpmu.world.control("alpha")`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:worlds: %s", got)
	}
}

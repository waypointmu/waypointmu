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
	r := c.extension(true, "waypointmu/favlayouts", `export function start() {
  wpmu.worlds.fields.register({id: "layout", label: "Use layout", type: "select", help: "h", options: () => ["", "a", {value: "b", label: "Bee"}]});
  wpmu.worlds.fields.register({id: "note", label: "Note", type: "text"});
  wpmu.worlds.fields.register({id: "on", label: "On", type: "toggle"});
}`, perm.UIWorlds)
	fields := c.rs.WorldFields()
	if len(fields) != 3 || fields[0].Key != "waypointmu/favlayouts.layout" || fields[0].Options[2].Label != "Bee" || fields[0].Help != "h" {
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
	if book.ext["alpha"]["waypointmu/favlayouts.layout"] != "b" {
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

func TestWorldsPermissionAndEvents(t *testing.T) {
	c, _ := newWorldsRig(t)
	un := c.extension(false, "third/x", `export function start() {}`, perm.UIWorlds)
	if got := c.run(un, `wpmu.worlds.list()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("unofficial: %s", got)
	}
	if got := c.run(un, `wpmu.events.on("world.connected", () => {})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("unofficial events: %s", got)
	}
	no := c.extension(true, "waypointmu/no", `export function start() {}`)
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
	ok := c.extension(true, "waypointmu/ok", `export function start() {
  wpmu.events.on("world.connected", (e) => wpmu.events.raise("heard", e.name));
}`, perm.UIWorlds)
	_ = ok
	c.bus.Raise("", "world.connected", map[string]any{"name": "alpha"})
	c.loop.RunUntilIdle()
	if g, found := c.bus.find("heard"); !found || g.args[0] != "alpha" {
		t.Fatalf("event: %v %v", found, g)
	}
}

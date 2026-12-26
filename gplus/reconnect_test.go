// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// A package's script is started once, but a session id has a new World on every connection and
// has none before GMCP starts: its listeners and what it publishes must reach the World.
func TestScriptOutlivesTheWorld(t *testing.T) {
	e, w, _ := newWorld(t, guiCaps, "", fixture())
	heard := 0
	cancel := w.OnLocal("dev/example/ship", UIPackage, func(any) { heard++ })
	e.Close("s1")
	if err := e.Publish("s1", "dev/example/ship", "View", map[string]any{"n": 1.0}); err != nil {
		t.Fatal("publishing between connections:", err)
	}
	if err := e.Publish("s1", "dev/example/ship", UIPackage, map[string]any{}); err == nil {
		t.Fatal("a reserved name was held")
	}
	w = e.Open("s1", "ship", "mud.example.org:4000")
	if d, _ := w.Local("dev/example/ship", "View"); Text(d) != Text(map[string]any{"n": 1.0}) {
		t.Fatal("what was published with no World:", d)
	}
	w.set("dev/example/ship", "a", "b")
	if heard != 1 {
		t.Fatal("the listener of the first connection heard", heard)
	}
	cancel()
	w.set("dev/example/ship", "a", "c")
	if heard != 1 {
		t.Fatal("a cancelled listener heard")
	}
}

// A widget that reads a name before its script published it has the game asked for it. The
// game's refusal must not stay on the package's own document.
func TestPublishedNameIsNotRefused(t *testing.T) {
	files := fixture()
	files["widgets/catalogue.xml"] = `<widgets><widget id="scope" name="Scope" default="true">
	  <table rows="{@View:rows}"><column key="name" title="Name"/></table></widget></widgets>`
	_, w, h := newWorld(t, guiCaps, "", files)
	w.SetPlaces(aboard)
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	if !h.subs["View"] {
		t.Fatal("not asked for:", h.subscribed())
	}
	no := false
	w.SetSubscribed([]gnext.SubEntry{{Pkg: "View", OK: &no, Err: "no_such_package"}})
	if err := w.Publish("dev/example/ship", "View", map[string]any{"rows": []any{map[string]any{"name": "Borg"}}}); err != nil {
		t.Fatal(err)
	}
	m := w.Model()
	if len(m.Widgets) != 1 {
		t.Fatal("widgets:", m.Widgets)
	}
	table := m.Widgets[0].Content
	if rows, _ := table.Props["rows"].([]any); len(rows) != 1 || table.Unavailable != "" || h.subs["View"] {
		t.Fatalf("rows %v, unavailable %q, asked %s", table.Props["rows"], table.Unavailable, h.subscribed())
	}
}

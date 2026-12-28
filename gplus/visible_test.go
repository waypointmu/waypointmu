// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// What is in view names what its screens and widgets read, and its watchers hear of a change
// before the model that shows it is built.
func TestVisible(t *testing.T) {
	e, w, h := newWorld(t, guiCaps, "", fixture())
	var told []gnext.Visibility
	cancel := e.OnVisible("s1", func(v gnext.Visibility) {
		told = append(told, v)
		// what a script publishes here must be in the model being built
		if err := w.Publish("dev/example/ship", "View", map[string]any{"n": len(told)}); err != nil {
			t.Fatal(err)
		}
	})
	w.SetPlaces(aboard)
	w.Model()
	if len(told) != 1 {
		t.Fatalf("told %d times", len(told))
	}
	v := told[0]
	reads := func(pkg, path string) bool { return slices.Contains(v.Reads[pkg], path) }
	if !v.Shown || !slices.Equal(v.Screens, []string{"chrome", "ops"}) || len(v.Widgets) != 0 {
		t.Fatalf("%+v", v)
	}
	// bound attributes, templates and filters, a condition, a table's rows, a palette's choice
	for _, r := range [][2]string{{"Char.Vitals", "hp"}, {"Char.Vitals", "load"}, {"Char.Vitals", "lamps"}, {"Char.Vitals", "dead"},
		{"Space.Contacts", "contacts"}, {"Char.Status", "mood"}, {"Char.Status", "condition"}, {"Nav", "active.title"}, {"UI", "target"}} {
		if !reads(r[0], r[1]) {
			t.Errorf("does not read %s:%s: %v", r[0], r[1], v.Reads)
		}
	}
	if reads("Room.Contacts", "contacts") || reads("Space.Detail", "name") {
		t.Errorf("reads what is not in view: %v", v.Reads)
	}
	if w.Model(); len(told) != 1 {
		t.Fatal("told again with nothing changed")
	}

	// the widgets view: its widgets, not the screens
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	w.Model()
	v = told[len(told)-1]
	if len(told) != 2 || len(v.Screens) != 0 || len(v.Widgets) == 0 || !reads("Room.Contacts", "contacts") || reads("Space.Contacts", "contacts") {
		t.Fatalf("%d %+v", len(told), v)
	}
	if err := w.SetView(TextOnly); err != nil {
		t.Fatal(err)
	}
	w.Model()
	v = told[len(told)-1]
	if len(v.Screens)+len(v.Widgets) != 0 || !reads("Char.Vitals", "") {
		t.Fatalf("text shows the panels only: %+v", v)
	}
	if err := w.SetView(Immersive); err != nil {
		t.Fatal(err)
	}

	// a window that has not drawn yet says "not seen": that hides nothing
	w.SetScreenShown(false)
	if now := w.Visible(); !now.Shown || len(now.Screens) == 0 {
		t.Fatalf("%+v", now)
	}
	w.SetScreenShown(true)
	w.Model()
	n := len(told)
	w.SetScreenShown(false)
	v = told[len(told)-1]
	if len(told) != n+1 || v.Shown || len(v.Screens)+len(v.Widgets)+len(v.Reads) != 0 {
		t.Fatalf("hidden: %+v", v)
	}
	// shown again: the watcher hears at once, and the window is told although it has not taken the last change
	changed := h.changed
	w.SetScreenShown(true)
	if len(told) != n+2 || !told[len(told)-1].Shown || h.changed == changed {
		t.Fatal("shown again", len(told), n, h.changed, changed)
	}

	cancel()
	w.SetScreenShown(false)
	if len(told) != n+2 {
		t.Fatal("told after cancel")
	}
}

// A widget definition a widget names is read, and a widget in its own window stays in view.
func TestVisibleDefsAndWindows(t *testing.T) {
	files := fixture()
	files["widgets/defs.xml"] = `<widget-defs><widget-def id="example.lamps" fallback="list"><art src="art/frame.mudart"/><prop name="rows"/>
	    <repeat ref="lamp" rows="{@Def.Data:rows}" step-y="24"><part fill="@color.ok"/></repeat></widget-def></widget-defs>`
	files["widgets/catalogue.xml"] = `<widgets><widget id="lamps" name="Lamps" default="true" zone="top"><example.lamps/></widget>
	  <widget id="plain" name="Plain" default="true" zone="top"><label text="{@Plain.Data:x}"/></widget></widgets>`
	_, w, _ := newWorld(t, guiCaps, "", files)
	w.SetPlaces(aboard)
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	m := w.Model()
	v := w.Visible()
	if !slices.Contains(v.Reads["Def.Data"], "rows") || !slices.Contains(v.Reads["Plain.Data"], "x") {
		t.Fatalf("%+v", v.Reads)
	}
	var id string
	for _, p := range m.Widgets {
		if p.Name == "Plain" {
			id = p.ID
		}
	}
	on := true
	if err := w.SetOptions(id, WidgetOptions{Window: &on}); err != nil {
		t.Fatal(err)
	}
	w.Model()
	w.SetScreenShown(true)
	w.SetScreenShown(false)
	v = w.Visible()
	if v.Shown || len(v.Widgets) != 1 || v.Widgets[0] != id || !slices.Contains(v.Reads["Plain.Data"], "x") || v.Reads["Def.Data"] != nil {
		t.Fatalf("hidden with one in a window: %+v", v)
	}
}

// A change anywhere in a large published document takes effect, and an unchanged one does nothing.
func TestPublishLargeDocument(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, "", fixture())
	w.SetPlaces(aboard)
	big := strings.Repeat("x", maxText+100)
	pub := func(z int) any {
		t.Helper()
		w.Model() // taken: a change is told again
		if err := w.Publish("dev/example/ship", "View", map[string]any{"a": big, "z": z}); err != nil {
			t.Fatal(err)
		}
		d, _ := w.Local("dev/example/ship", "View")
		return d.(map[string]any)["z"]
	}
	if got := pub(1); got != 1.0 {
		t.Fatal(got)
	}
	n := h.changed
	if got := pub(2); got != 2.0 || h.changed == n {
		t.Fatal("a change after the first 64 KB was dropped:", got)
	}
	n = h.changed
	if pub(2); h.changed != n {
		t.Fatal("an unchanged document redraws")
	}
}

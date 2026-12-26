// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"errors"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

func no(pkg, code string) gnext.SubEntry {
	f := false
	return gnext.SubEntry{Pkg: pkg, OK: &f, Err: code}
}

func yes(pkg string) gnext.SubEntry { return gnext.SubEntry{Pkg: pkg} }

func widget(m *Model, id string) *PlacedWidget {
	for _, p := range m.Widgets {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func TestRefusedDataIsMarkedAndRecovers(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, t.TempDir(), fixture())
	w.SetPlaces(aboard)
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	if err := w.Move("health", ZoneLeft, 0, 0, -1); err != nil {
		t.Fatal(err)
	}
	w.SetData("Char.Vitals", map[string]any{"hp": 42.0})
	m := w.Model()
	before := widget(m, "health")
	if before == nil || before.Unavailable != "" || before.Content.Props["value"] != 42.0 {
		t.Fatalf("before: %+v", before)
	}

	n := h.changed
	w.SetSubscribed([]gnext.SubEntry{no("Char.Vitals", "not_available"), yes("Room.Contacts")})
	if h.changed == n {
		t.Fatal("not told")
	}
	m = w.Model()
	got := widget(m, "health")
	if got == nil || got.Unavailable != "not available here" || got.Content.Unavailable == "" {
		t.Fatalf("refused: %+v", got)
	}
	if _, stale := got.Content.Props["value"]; stale {
		t.Fatalf("the old value is still shown: %v", got.Content.Props)
	}
	if got.Zone != ZoneLeft {
		t.Fatal("the arrangement moved")
	}

	// a change of place asks again, and it stays marked until the game answers
	delete(h.subs, "Char.Vitals")
	w.SetPlaces([]gnext.Place{{Kind: "ship", ID: "bk"}, {Kind: "console", ID: "ops", Label: "again"}})
	if !h.subs["Char.Vitals"] {
		t.Fatal("not asked again")
	}
	if widget(w.Model(), "health").Unavailable == "" {
		t.Fatal("unmarked before the answer")
	}
	w.SetSubscribed([]gnext.SubEntry{yes("Char.Vitals")})
	w.SetData("Char.Vitals", map[string]any{"hp": 7.0})
	if got := widget(w.Model(), "health"); got.Unavailable != "" || got.Content.Unavailable != "" || got.Content.Props["value"] != 7.0 {
		t.Fatalf("recovered: %+v", got)
	}

	// taken away later without a request
	w.SetSubscribed([]gnext.SubEntry{})
	if widget(w.Model(), "health").Unavailable == "" {
		t.Fatal("a package taken away is not marked")
	}
	// and a document that says so itself
	w.SetData("Char.Vitals", map[string]any{"unavailable": "Read this from engineering.\x1b[31m"})
	if got := widget(w.Model(), "health").Unavailable; got != "Read this from engineering. [31m" {
		t.Fatalf("reason %q", got)
	}
}

func TestUnavailableCommandDisablesItsControls(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, "", fixture())
	w.SetPlaces(aboard)
	ns := nodes(w.Model())
	var button, table *Node
	for _, n := range ns {
		switch n.Local {
		case "go":
			button = n
		case "contacts":
			table = n
		}
	}
	if button == nil || table == nil {
		t.Fatalf("nodes: %v", ns)
	}
	w.CommandUnavailable("view.go", "You cannot do that from here.")
	w.CommandUnavailable("target.lock", "Man tactical first.")
	ns = nodes(w.Model())
	if n := ns[button.ID]; !n.Disabled || n.Unavailable != "You cannot do that from here." {
		t.Fatalf("button: %+v", n)
	}
	// the table also selects: it stays operable, marked
	if n := ns[table.ID]; n.Disabled || n.Unavailable != "Man tactical first." {
		t.Fatalf("table: %+v", n)
	}
	h.cmds = nil
	if err := w.Activate(Event{Target: button.ID, Event: "click"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("click: %v", err)
	}
	if err := w.Activate(Event{Target: table.ID, Event: "select", Key: "1", Value: map[string]any{"name": "x"}}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("select: %v", err)
	}
	if len(h.cmds) != 0 {
		t.Fatalf("sent %v", h.cmds)
	}
	if ui, ok := w.Local("dev/example/ship", UIPackage); !ok || ui.(map[string]any)["target"] != "1" {
		t.Fatalf("the selection did not happen: %v", ui)
	}
	if w.Key("g") {
		t.Fatal("the key letter worked")
	}
	w.SetPlaces([]gnext.Place{{Kind: "ship", ID: "bk"}, {Kind: "console", ID: "ops", Label: "again"}})
	ns = nodes(w.Model())
	for _, n := range ns {
		if n.Disabled {
			t.Fatalf("still disabled after the places changed: %+v", n)
		}
	}
}

// SPEC.3 3.1.5: a command comes only from a control the player can see: one in the model last drawn.
// A control that is not there (not in the place any more, or never drawn) sends nothing.
func TestNoCommandFromAControlThePlayerCannotSee(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, "", fixture())
	w.SetPlaces(aboard)
	var button *Node
	for _, n := range nodes(w.Model()) {
		if n.Local == "go" {
			button = n
		}
	}
	if button == nil {
		t.Fatal("the button is not drawn")
	}
	// the player leaves: the screen with the button is no longer drawn
	w.SetPlaces(nil)
	if _, ok := nodes(w.Model())[button.ID]; ok {
		t.Fatal("the button is still drawn with no place")
	}
	h.cmds = nil
	if err := w.Activate(Event{Target: button.ID, Event: "click"}); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("a control that is not drawn was activated: %v", err)
	}
	if err := w.Activate(Event{Target: "main/never-drawn", Event: "click"}); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("an unknown control: %v", err)
	}
	if len(h.cmds) != 0 {
		t.Fatalf("sent %v", h.cmds)
	}
}

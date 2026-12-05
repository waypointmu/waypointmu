// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// Every kind renders as a catalogue widget, and every prop it sends is one that widget takes.
func TestKindsMatchTheCatalogue(t *testing.T) {
	for _, k := range Kinds() {
		w, ok := ui.Lookup(k.Widget)
		if !ok {
			t.Fatalf("%s renders as unknown widget %q", k.Name, k.Widget)
		}
		if k.Container != w.Container && !k.Window {
			t.Errorf("%s: container %v but widget %s container %v", k.Name, k.Container, w.Name, w.Container)
		}
		for _, p := range k.Props {
			if p.Widget == "-" || p.ReadOnly {
				continue
			}
			name := p.Name
			if p.Widget != "" {
				name = p.Widget
			}
			if !widgetTakes(k.Widget, name) {
				t.Errorf("%s: prop %s is sent as %q, which widget %s does not take", k.Name, p.Name, name, k.Widget)
			}
		}
		for _, ev := range k.Events {
			if !w.AcceptsEvent(ev) && ev != "close" && ev != "resize" && ev != "move" && ev != "minimise" &&
				ev != "restore" && ev != "lock" && ev != "unlock" && ev != "attach" && ev != "detach" && ev != "done" &&
				ev != "change" && ev != "show" && ev != "hide" { // element events every kind raises (kinds.go defKind)
				t.Errorf("%s: event %s is not one widget %s raises", k.Name, ev, k.Widget)
			}
		}
	}
}

func widgetTakes(widget, prop string) bool {
	n := &ui.Node{ID: "x", Widget: widget, Props: map[string]ui.Value{prop: nil}}
	trees := ui.NewTrees(ui.Options{})
	// a nil value passes the type check, so only the prop's existence is tested; required
	// props are filled with a string so the check reaches them
	w, _ := ui.Lookup(widget)
	for _, ps := range w.Props {
		if ps.Required && ps.Name != prop {
			n.Props[ps.Name] = "x"
		}
	}
	_, err := trees.Mount("engine", "s", ui.Surface{Kind: "panel"}, n)
	return err == nil
}

func TestKindLookupAndCheck(t *testing.T) {
	for in, want := range map[string]string{"label": "label", "Label": "label", "MiniConsole": "console",
		"miniconsole": "console", "Adjustable.Container": "adjustable", "userwindow": "window", "HBox": "hbox"} {
		k, ok := KindOfElement(in)
		if !ok || k.Name != want {
			t.Errorf("%s: got %v", in, k)
		}
	}
	k, _ := KindOfElement("gauge")
	if v, err := k.check("width", 120); err != nil || v != "120px" {
		t.Fatalf("width 120: %v %v", v, err)
	}
	if v, err := k.check("x", "-20%"); err != nil || v != "80%" {
		t.Fatalf("x -20%%: %v %v", v, err)
	}
	if _, err := k.check("orientation", "sideways"); err == nil {
		t.Fatal("bad orientation accepted")
	}
	if _, err := k.check("value", "ten"); err == nil {
		t.Fatal("string value for a number accepted")
	}
	if v, err := k.check("value", 7); err != nil || v != 7.0 {
		t.Fatalf("value 7: %v %v", v, err)
	}
	if _, err := k.check("frac", 0.5); err == nil {
		t.Fatal("read-only frac written")
	}
	if _, err := k.check("nosuch", 1); err == nil {
		t.Fatal("unknown prop accepted")
	}
}

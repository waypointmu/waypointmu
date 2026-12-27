// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"strings"
	"testing"
)

func TestScriptRaisesTheTextport(t *testing.T) {
	files := fixture()
	files["layouts/ops-cell.layout.xml"] = `<layout format="1" id="ops-cell" version="1"><screen id="ops">
	  <transition ref="textport" on="expand|shrink" ms="330" ease="outCubic"/><textport/></screen></layout>`
	files["layouts/chrome.layout.xml"] = files["layouts/floor.layout.xml"] // its art-state is animation
	caps := Caps{Client: "Test", Surface: Terminal, Classes: []string{"cell", "text"}, Colour: "truecolor", Cols: 100}
	e, w, h := newWorld(t, caps, "", files)
	w.SetPlaces(aboard)
	m := w.Model()
	if m.Textport.Expanded || m.Textport.Expand == nil || m.Textport.Expand.MS != 330 || m.Textport.Shrink == nil {
		t.Fatalf("textport %+v", m.Textport)
	}
	// a front end without the animation set still follows these, so they are not reported
	if slices.ContainsFunc(h.reports, func(r string) bool { return strings.Contains(r, "unsupported_animation") }) {
		t.Fatal(h.reports)
	}
	n := h.changed
	if on, err := w.Textport("dev/example/ship", "expand"); err != nil || !on || h.changed == n || !w.Model().Textport.Expanded {
		t.Fatal(on, err)
	}
	// the widgets view has no expanded text
	w.RaiseTextport(true)
	if err := w.SetView(Widgets); err != nil || w.Model().Presentation != Widgets || w.Model().Textport.Expanded {
		t.Fatal("expanded among widgets", err, w.Model().Textport)
	}
	if err := w.SetView(Immersive); err != nil {
		t.Fatal(err)
	}
	if on, err := w.Textport("dev/example/ship", "toggle"); err != nil || on {
		t.Fatal(on, err)
	}
	// as in a script's start, before its package is presented: nothing happens, nothing is raised
	if on, err := w.Textport("someone/else", "expand"); err != nil || on || w.Raised() {
		t.Fatal("a package not presented here:", on, err)
	}
	if _, err := w.Textport("dev/example/ship", "hide"); err == nil {
		t.Fatal("hide was accepted")
	}
	caps.ReducedMotion = true
	e.SetCaps(caps)
	if m := w.Model(); m.Textport.Expand.MS != 0 {
		t.Fatalf("reduced motion: %+v", m.Textport.Expand)
	}
}

func TestASuggestedFloatStartsAtTheSide(t *testing.T) {
	files := fixture()
	files["widgets/catalogue.xml"] = `<widgets><widget id="over" name="Over" default="true" zone="float"><label text="x"/></widget></widgets>`
	_, w, _ := newWorld(t, guiCaps, "", files)
	w.SetPlaces(aboard)
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	m := w.Model()
	if len(m.Widgets) != 1 || m.Widgets[0].Zone != ZoneRight {
		t.Fatalf("%+v", m.Widgets)
	}
}

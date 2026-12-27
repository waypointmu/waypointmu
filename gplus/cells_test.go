// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"strings"
	"testing"
)

// A front end without pixels gets a package's own widget as its fallback unless the drawing has
// character art.
func TestWidgetDefsInCells(t *testing.T) {
	caps := Caps{Client: "Test", Surface: Terminal, Classes: []string{"cell", "text"}, Colour: "truecolor", Cols: 100}
	lamps := `<layout format="1" id="ops-cell" version="1"><screen id="ops"><example.lamps id="lamps" rows="{@Char.Vitals:lamps}"/><textport/></screen></layout>`
	for _, test := range []struct {
		art, want string
	}{
		{art, "list"},
		{strings.Replace(art, `"layers":[`, `"cells":[{"cols":10,"rows":3,"parts":[{"layer":0,"x":0,"y":0,"lines":[[["##"]]]}]}],"layers":[`, 1), "drawing"},
	} {
		files := fixture()
		files["layouts/ops-cell.layout.xml"] = lamps
		files["art/frame.mudart"] = test.art
		_, w, _ := newWorld(t, caps, "", files)
		w.SetPlaces(aboard)
		got := ""
		for _, n := range nodes(w.Model()) {
			if n.Local == "lamps" {
				got = n.Widget
			}
		}
		if got != test.want {
			t.Errorf("widget %q, want %q", got, test.want)
		}
	}
}

// A terminal that paints vector art itself (Anchored) is given a package's widget although the
// drawing has no character art.
func TestWidgetDefsPainted(t *testing.T) {
	caps := Caps{Client: "Test", Surface: Terminal, Classes: []string{"cell", "text"}, Colour: "truecolor", Cols: 100, Anchored: true}
	files := fixture()
	files["layouts/ops-cell.layout.xml"] = `<layout format="1" id="ops-cell" version="1"><screen id="ops"><example.lamps id="lamps" rows="{@Char.Vitals:lamps}"/><textport/></screen></layout>`
	_, w, _ := newWorld(t, caps, "", files)
	w.SetPlaces(aboard)
	got := ""
	for _, n := range nodes(w.Model()) {
		if n.Local == "lamps" {
			got = n.Widget
		}
	}
	if got != "drawing" {
		t.Errorf("widget %q, want drawing", got)
	}
}

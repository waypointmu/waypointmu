// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"strings"
	"testing"
)

// A drawing widget keeps the children anchored to its art on a graphical client, and no others.
func TestWidgetDefAnchoredChildren(t *testing.T) {
	layout := `<layout format="1" id="ops-cell" version="1"><screen id="ops"><example.lamps id="lamps" rows="{@Char.Vitals:lamps}">` +
		`<label id="over" anchor="lamp" text="x"/><label id="loose" text="y"/></example.lamps><textport/></screen></layout>`
	for _, test := range []struct {
		classes []string
		want    int
	}{
		{[]string{"graphical", "text"}, 1},
		{[]string{"cell", "text"}, 0},
	} {
		caps := Caps{Client: "Test", Surface: Terminal, Classes: test.classes, Colour: "truecolor", Cols: 100}
		files := fixture()
		files["layouts/ops-cell.layout.xml"] = layout
		files["layouts/ops.layout.xml"] = strings.Replace(layout, `id="ops-cell"`, `id="ops"`, 1)
		_, w, _ := newWorld(t, caps, "", files)
		w.SetPlaces(aboard)
		found := false
		for _, n := range nodes(w.Model()) {
			if n.Local != "lamps" {
				continue
			}
			found = true
			if len(n.Children) != test.want {
				t.Errorf("%v: %d children, want %d", test.classes, len(n.Children), test.want)
			}
		}
		if !found {
			t.Errorf("%v: the widget is not drawn", test.classes)
		}
	}
}

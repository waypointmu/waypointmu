// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"strings"
	"testing"
)

// A label takes a tooltip (the common tip prop) and fires enter as well as hover and leave; a box
// takes a width for each side of its border, and the values reach the widget tree.
func TestLabelTipEnterAndBoxSideBorders(t *testing.T) {
	lbl, ok := Lookup("label")
	if !ok || !lbl.AcceptsEvent("enter") || !lbl.AcceptsEvent("leave") || !lbl.AcceptsEvent("hover") {
		t.Fatalf("label events: %+v", lbl.Events)
	}
	box, _ := Lookup("box")
	for _, p := range []string{"borderTop", "borderRight", "borderBottom", "borderLeft"} {
		if _, ok := box.prop(p); !ok {
			t.Fatalf("box has no %s", p)
		}
	}
	tr := NewTrees(Options{})
	root := &Node{ID: "frame", Widget: "box", Props: map[string]Value{"borderTop": 2.0, "borderRight": 0.0, "borderBottom": 1.0, "borderLeft": 3.0},
		Children: []*Node{{ID: "hp", Widget: "label", Props: map[string]Value{"text": "hp", "tip": "hit points"}}}}
	if _, err := tr.Mount("u", "s", Surface{Kind: "screen"}, root); err != nil {
		t.Fatal(err)
	}
	snap := jsonOf(t, tr.Snapshot("s"))
	for _, want := range []string{`"tip":"hit points"`, `"borderTop":2`, `"borderLeft":3`} {
		if !strings.Contains(snap, want) {
			t.Fatalf("tree has no %s: %s", want, snap)
		}
	}
	bad := &Node{ID: "frame", Widget: "box", Props: map[string]Value{"borderTop": "thick"}}
	if _, err := tr.Mount("u", "s2", Surface{Kind: "screen"}, bad); err == nil {
		t.Fatal("a text border width was accepted")
	}
}

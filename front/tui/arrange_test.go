// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// The CMCP arranger restacks a row that does not fit, drops what has no room (last child first),
// gives the textport the rest inside the GAME OUTPUT ring, and honours the terminal order hint.
func TestArrangeCmcp(t *testing.T) {
	lbl := func(id, text string, order int) *ui.Node {
		n := &ui.Node{ID: ui.NodeID(id), Widget: "cmcp.label", Props: map[string]ui.Value{"text": text}}
		if order != 0 {
			n.Layout.TUI = &ui.Layout{Order: order}
		}
		return n
	}
	wide := strings.Repeat("x", 50)
	root := &ui.Node{ID: "root", Widget: "box", Layout: ui.Layout{Dir: "col"}, Children: []*ui.Node{
		{ID: "title", Widget: "cmcp.label", Props: map[string]ui.Value{"text": "TITLE"}, Layout: ui.Layout{H: "30px", TUI: &ui.Layout{H: "16px"}}},
		{ID: "row", Widget: "box", Layout: ui.Layout{Dir: "row", Weight: 1}, Children: []*ui.Node{
			lbl("b", "B"+wide, 2), lbl("a", "A"+wide, 1),
		}},
		{ID: "orders", Widget: "box", Layout: ui.Layout{Dir: "row", H: "64px"}, Children: []*ui.Node{{ID: "o", Widget: "cmcp.table"}, lbl("p", "MORE", 0)}},
		{ID: "text", Widget: "textport", Layout: ui.Layout{H: "128px"}},
	}}
	lay := arrangeCmcp(root, Rect{0, 0, 80, 19}, 48, true)
	at := map[string]Rect{}
	for _, p := range lay.leaves {
		at[string(p.n.ID)] = p.r
	}
	if at["title"].Y != 0 || at["a"].Y != 1 || at["b"].Y != 2 {
		t.Fatalf("the row is not stacked in order: %v", at)
	}
	if _, ok := at["o"]; ok {
		t.Fatalf("the last row was not cut for the text pane: %v", at)
	}
	if !lay.hasTxt || !lay.framed || lay.outer.Y != 3 || lay.outer.H != 16 || lay.text != (Rect{1, 4, 78, 14}) {
		t.Fatalf("text pane %v in %v (framed %v)", lay.text, lay.outer, lay.framed)
	}
	if !isCmcpTree(root) || isCmcpTree(&ui.Node{Widget: "box", Children: []*ui.Node{{Widget: "label"}}}) {
		t.Fatal("isCmcpTree")
	}
}

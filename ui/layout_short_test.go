// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"testing"
)

// A widget's rows in a terminal: parts with nothing to show take no row and no gap, and a box too
// short for the content loses rows from the bottom, never a gauge from the middle.
func TestTerminalColumnEmptyAndShort(t *testing.T) {
	label := func(id string) *Node {
		return &Node{ID: NodeID(id), Widget: "label", Props: map[string]Value{"text": id}}
	}
	col := func(kids ...*Node) *Node {
		return &Node{ID: "root", Widget: "col", Layout: Layout{Dir: "col", Gap: "1c"}, Children: kids}
	}
	empty := &Node{ID: "bars", Widget: "col", Layout: Layout{Dir: "col"}, Children: []*Node{
		{ID: "none", Widget: "label", Props: map[string]Value{"text": ""}}}}
	res, err := Solve(col(label("name"), empty, label("group")), 20, 10, Nominal, "tui")
	if err != nil {
		t.Fatal(err)
	}
	if got := res["group"].Row; got != 2 {
		t.Fatalf("after an empty part the next one is at row %d, want 2 (one gap)", got)
	}
	var kids []*Node
	for i := 0; i < 12; i++ {
		kids = append(kids, label(fmt.Sprintf("r%d", i)))
	}
	res, err = Solve(col(kids...), 20, 8, Nominal, "tui")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		b := res[NodeID(fmt.Sprintf("r%d", i))]
		if b.Row != i || b.Rows != 1 {
			t.Fatalf("row %d of a short box is at %d, %d high; want at %d, 1 high", i, b.Row, b.Rows, i)
		}
	}
}

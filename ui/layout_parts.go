// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"math"
	"slices"
	"strings"
)

// The parts of a declared widget (a cairn layout: vbox, label, gauge, list with style roles) as a
// terminal measures them. The roles are the node's "role" prop; how each is painted is front/tui's.

// HasRole reports whether n's role prop holds the word name ("card danger" holds "card").
func HasRole(n *Node, name string) bool {
	s, _ := n.Props["role"].(string)
	return slices.Contains(strings.Fields(s), name)
}

func nodeLabel(n *Node) string {
	s, _ := n.Props["label"].(string)
	return s
}

// PartInset is the cells a part keeps around its children in a terminal: a titled card its border
// and a space inside it, a titled section its heading row, a widget's body one column each side.
func PartInset(n *Node) (left, top, right, bottom int) {
	switch {
	case HasRole(n, "card") && nodeLabel(n) != "":
		return 2, 1, 2, 1
	case HasRole(n, "section") && nodeLabel(n) != "":
		return 0, 1, 0, 0
	case HasRole(n, "widget"):
		return 1, 0, 1, 0
	}
	return 0, 0, 0, 0
}

// MemberRows is how many rows one entry of a list with the role "members" takes: its name, and
// its bar when it has one.
func MemberRows(row Value) int {
	if m, ok := row.(map[string]Value); ok {
		if mx, _ := m["max"].(float64); mx > 0 {
			return 2
		}
	}
	return 1
}

// partRows is the natural height of the leaf parts that only exist with a role.
func partRows(n *Node) (int, bool) {
	if n.Widget == "list" && HasRole(n, "members") {
		rows, _ := n.Props["rows"].([]Value)
		t := 0
		for _, r := range rows {
			t += MemberRows(r)
		}
		return t, true
	}
	return 0, false
}

// terminalHides reports a part that has no place in cells: an avatar.
func terminalHides(n *Node) bool { return n.Widget == "label" && HasRole(n, "avatar") }

// partCols is the width a child of a row takes when a sibling is weighted: a label its text, as
// in a flex row. ok is false for anything else.
func (s *solver) partCols(c *Node) (int, bool) {
	l := s.eff(c)
	if c.Widget != "label" || l.Weight > 0 || l.W != "" {
		return 0, false
	}
	t, _ := c.Props["text"].(string)
	w := len([]rune(t))
	if w > 0 && HasRole(c, "badge") {
		w += 2
	}
	return w, true
}

// wholeRows is a gap in a column of a terminal: a few pixels are none, most of a row is a row.
func wholeRows(gap float64) float64 { return math.Floor(gap + 0.3) }

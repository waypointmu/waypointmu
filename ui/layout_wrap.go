// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "strings"

// A row whose style asks the graphical client to wrap it (css "flex-flow: row wrap" or
// "flex-wrap: wrap") does the same in a terminal: its children take the width of their text,
// packed from the left one cell apart, and a child that does not fit starts the next row.

func (s *solver) wraps(n *Node) bool {
	if s.front != "tui" || s.eff(n).Dir != "row" {
		return false
	}
	st, _ := n.Props["style"].(map[string]Value)
	css, _ := st["css"].(map[string]Value)
	for _, k := range []string{"flex-flow", "flex-wrap"} {
		if v, _ := css[k].(string); strings.Contains(v, "wrap") && !strings.Contains(v, "nowrap") {
			return true
		}
	}
	return false
}

// textCells is the width in cells of n's own content: its text, or its children's side by side.
func (s *solver) textCells(n *Node) int {
	text := func() int {
		for _, k := range []string{"text", "label", "value"} {
			if v, ok := n.Props[k]; ok && v != nil {
				return len([]rune(Format(v)))
			}
		}
		return 0
	}
	switch n.Widget {
	case "button":
		return text() + 4 // "[ text ]"
	case "label", "text", "heading", "link":
		return text()
	case "badge":
		return text() + 2
	}
	col := s.eff(n).Dir == "col"
	w := 0
	for _, c := range n.Children {
		if !s.visible(c) {
			continue
		}
		cw := s.textCells(c)
		switch {
		case col:
			w = max(w, cw)
		case cw > 0 && w > 0:
			w += 1 + cw
		default:
			w += cw
		}
	}
	return w
}

// wrapRows is how many rows n's children take in w cells.
func (s *solver) wrapRows(n *Node, w int) int {
	rows, x := 1, 0
	for _, c := range n.Children {
		if !s.visible(c) {
			continue
		}
		cw := min(s.textCells(c), w)
		if cw == 0 {
			continue
		}
		if x > 0 && x+1+cw > w {
			rows, x = rows+1, 0
		}
		if x > 0 {
			x++
		}
		x += cw
	}
	return rows
}

func (s *solver) placeWrap(kids []*Node, x, y float64, w int) {
	col, row := 0, 0
	for _, c := range kids {
		cw := min(s.textCells(c), w)
		if cw == 0 {
			continue
		}
		if col > 0 && col+1+cw > w {
			row, col = row+1, 0
		}
		if col > 0 {
			col++
		}
		s.placePacked(c, x+float64(col), y+float64(row), cw)
		col += cw
	}
}

func (s *solver) placePacked(n *Node, x, y float64, w int) {
	s.record(n, x, y, float64(w), 1, Box{})
	col := 0
	for _, c := range n.Children {
		if !s.visible(c) {
			continue
		}
		cw := s.textCells(c)
		if cw == 0 {
			continue
		}
		if col > 0 {
			col++
		}
		cw = min(cw, w-col)
		if cw <= 0 {
			return
		}
		s.placePacked(c, x+float64(col), y, cw)
		col += cw
	}
}

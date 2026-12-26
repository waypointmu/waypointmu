// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"math"
	"strings"
)

// A row whose style asks the graphical client to wrap it (css "flex-flow: row wrap" or
// "flex-wrap: wrap") does the same in a terminal: its children take the width of their text,
// packed from the left one cell apart, and a child that does not fit starts the next row.

func (s *solver) wraps(n *Node) bool {
	if s.front != "tui" || s.eff(n).Dir != "row" {
		return false
	}
	if packsRow(n) {
		return true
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
	if w, ok := partCells(n); ok {
		return w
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

// naturalRows is how many rows n's content takes in w cells, for a terminal: text its lines, a
// gauge or a button one, a column the sum of its children and a row the tallest of them. ok is
// false for what has no size of its own (a console, a list, a map, a picture, anything weighted):
// those share the rows the measured children leave, as GMCP+ views do in a terminal.
func (s *solver) naturalRows(n *Node, w int) (rows int, ok bool) {
	l := s.eff(n)
	if l.Grow > 0 && n.Widget != "stack" && n.Widget != "col" && n.Widget != "box" {
		return 0, false
	}
	if l.Weight > 0 && n.Widget != "stack" && n.Widget != "col" && n.Widget != "box" {
		return 0, false
	}
	if r, ok := partRows(n); ok {
		return r, true
	}
	if h, err := s.length(l.H); err == nil {
		if h.Fr > 0 {
			return 0, false
		}
		if len(h.Terms) == 1 && h.Terms[0].Unit == "c" {
			return int(math.Round(h.Terms[0].Val)), true
		}
	}
	lines := func(text string) int {
		if text == "" {
			return 0
		}
		t := 0
		for _, para := range strings.Split(text, "\n") {
			used := 0
			t++
			for _, word := range strings.Fields(para) {
				ww := len([]rune(word))
				switch {
				case used == 0:
					used = ww
				case used+1+ww <= w:
					used += 1 + ww
				default:
					t++
					used = ww
				}
			}
		}
		return t
	}
	text := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := n.Props[k]; ok && v != nil {
				return Format(v)
			}
		}
		return ""
	}
	switch n.Widget {
	case "label":
		if _, img := n.Props["image"]; img {
			return 0, false
		}
		if text("text", "label") == "" {
			return 0, true
		}
		return 1, true
	case "text", "heading", "badge", "notice":
		return lines(text("value", "text", "template")), true
	case "button", "toggle", "select", "slider", "input", "link", "separator", "menubar", "statusbar":
		return 1, true
	case "gauge", "meter":
		if o := text("orientation"); o == "vertical" || o == "batty" {
			return 0, false
		}
		return 1, true
	case "box", "stack", "row", "col":
	default:
		return 0, false
	}
	if text("title") != "" || text("border") != "" {
		return 0, false
	}
	il, it, ir, ib := PartInset(n)
	w = max(w-il-ir, 1)
	if s.wraps(n) {
		return s.wrapRows(n, w), true
	}
	if l.Wrap && l.Dir == "row" {
		return s.flexRows(n, l, w)
	}
	if l.Dir == "abs" || l.Dir == "grid" || l.Dir == "stack" {
		return 0, false
	}
	gap := 0
	if g, err := s.length(l.Gap); err == nil && l.Dir != "row" {
		gap = int(wholeRows(s.vy(g, 0)))
	}
	if len(n.Children) == 0 {
		return 0, false // a placeholder or a spacer: it takes what it is given
	}
	shown := 0
	for _, c := range n.Children {
		if !s.visible(c) {
			continue
		}
		if l.Dir != "row" && s.eff(c).Weight > 0 {
			return 0, false // it grows into the spare rows
		}
		cw := w
		if l.Dir == "row" {
			cw = max(w/len(n.Children), 1)
		}
		cr, cok := s.naturalRows(c, cw)
		if !cok {
			return 0, false
		}
		switch {
		case l.Dir == "row":
			rows = max(rows, cr)
		case cr > 0:
			rows += cr
			shown++
		}
	}
	if shown > 1 {
		rows += gap * (shown - 1)
	}
	return rows + it + ib, true
}

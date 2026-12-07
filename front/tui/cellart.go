// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import "github.com/waypointmu/waypointmu/ui"

// A canvas's "cells" prop is compiled art in characters (ui/mudart CellGrid): sizes, each a list
// of parts at x, y whose lines are runs, a number of cells left untouched or [text, foreground,
// background, width]. A script may set the prop itself, so everything here is taken as it comes:
// drawing is clipped to the grid and Buffer.Set drops what must not reach a terminal.

// cellArt is the largest grid of a canvas that fits a w x h box.
func cellArt(n *ui.Node, w, h int) (map[string]ui.Value, bool) {
	if n.Widget != "canvas" {
		return nil, false
	}
	list, _ := n.Props["cells"].([]ui.Value)
	var best map[string]ui.Value
	area := 0.0
	for _, v := range list {
		g, _ := v.(map[string]ui.Value)
		cols, ok1 := num(g["cols"])
		rows, ok2 := num(g["rows"])
		if !ok1 || !ok2 || !(cols >= 1 && cols <= float64(w) && rows >= 1 && rows <= float64(h)) {
			continue
		}
		if cols*rows > area {
			best, area = g, cols*rows
		}
	}
	return best, best != nil
}

// offset is a number of cells from a prop, held to what can matter.
func offset(v ui.Value) int {
	f, ok := num(v)
	if !ok || !(f > -10000) {
		return -10000
	}
	return int(min(f, 10000))
}

// drawCellArt draws a grid at the top of r, centred across it.
func (c *composer) drawCellArt(g map[string]ui.Value, r Rect) {
	cols, rows := offset(g["cols"]), offset(g["rows"])
	area := Rect{X: r.X + (r.W-cols)/2, Y: r.Y, W: cols, H: rows}
	old := c.b.Clip(area.intersect(c.b.clip))
	defer c.b.Clip(old)
	right := area.X + area.W
	parts, _ := g["parts"].([]ui.Value)
	budget := 4 * cols * rows // cells written, however many parts there are
	for _, v := range parts {
		p, _ := v.(map[string]ui.Value)
		lines, _ := p["lines"].([]ui.Value)
		x0, y := area.X+offset(p["x"]), area.Y+offset(p["y"])
		for _, l := range lines {
			if y >= area.Y+area.H || budget <= 0 {
				break
			}
			runs, _ := l.([]ui.Value)
			x := x0
			for _, it := range runs {
				if x >= right || budget <= 0 {
					break
				}
				run, ok := it.([]ui.Value)
				if !ok {
					x += max(offset(it), 0)
					continue
				}
				if len(run) == 0 {
					continue
				}
				x += c.cellRun(x, y, right, run, &budget)
			}
			y++
		}
	}
}

// cellRun writes one run and returns the cells it covers: its width, else its text's.
func (c *composer) cellRun(x, y, right int, run []ui.Value, budget *int) int {
	text, _ := run[0].(string)
	var st Style
	if len(run) > 1 {
		if s, ok := run[1].(string); ok {
			st.FG, st.HasFG = hexRGB(s)
		}
	}
	if len(run) > 2 {
		if s, ok := run[2].(string); ok {
			st.BG, st.HasBG = hexRGB(s)
		}
	}
	width := 0
	if len(run) > 3 {
		width = max(offset(run[3]), 0)
	}
	used := 0
	for _, r := range text {
		w := RuneWidth(r)
		if w == 0 {
			continue
		}
		if width > 0 && used+w > width || x+used >= right || *budget <= 0 {
			break
		}
		c.b.Set(x+used, y, r, st)
		used += w
		*budget -= w
	}
	for ; used < width && x+used < right && *budget > 0; used++ {
		c.b.Set(x+used, y, ' ', st)
		*budget--
	}
	return max(used, width)
}

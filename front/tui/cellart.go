// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"math"

	"github.com/waypointmu/waypointmu/ui"
)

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

// art is the grid a canvas shows here, none on a terminal that cannot show character art.
func (c *composer) art(n *ui.Node, r Rect) (map[string]ui.Value, bool) {
	if c.noArt {
		return nil, false
	}
	return cellArt(n, r.W, r.H)
}

// artArea is where a grid is drawn in r: at the top, centred across it.
func artArea(g map[string]ui.Value, r Rect) Rect {
	cols, rows := offset(g["cols"]), offset(g["rows"])
	return Rect{X: r.X + (r.W-cols)/2, Y: r.Y, W: cols, H: rows}
}

// anchored draws the live widgets of a drawing: a child anchored to a part stands in the cells
// that part's box covers. The other children are the fallback, which the drawing replaces.
func (c *composer) anchored(win string, n *ui.Node, g map[string]ui.Value, r Rect) {
	view, _ := n.Props["viewBox"].([]ui.Value)
	boxes, _ := n.Props["boxes"].(map[string]ui.Value)
	if len(view) != 4 || len(boxes) == 0 {
		return
	}
	var v [4]float64
	for i := range v {
		v[i], _ = num(view[i])
	}
	if !(v[2] > 0 && v[3] > 0) {
		return
	}
	area := artArea(g, r)
	for _, k := range n.Children {
		box, _ := boxes[k.Layout.Anchor].([]ui.Value)
		if k.Layout.Anchor == "" || k.Layout.Hidden || len(box) != 4 {
			continue
		}
		var b [4]float64
		for i := range b {
			b[i], _ = num(box[i])
		}
		// the cells the box's edges are nearest to, at least one, inside the drawing
		span := func(from, size, v0, vsize float64, cells int) (int, int) {
			a := int(math.Round((from - v0) / vsize * float64(cells)))
			z := int(math.Round((from + size - v0) / vsize * float64(cells)))
			a = max(0, min(a, cells-1))
			return a, max(1, min(z, cells)-a)
		}
		x, w := span(b[0], b[2], v[0], v[2], area.W)
		y, h := span(b[1], b[3], v[1], v[3], area.H)
		at := Rect{X: area.X + x, Y: area.Y + y, W: w, H: h}
		child := *k
		child.Layout = ui.Layout{Dir: k.Layout.Dir, Gap: k.Layout.Gap, Pad: k.Layout.Pad}
		res, err := ui.Solve(&child, float64(at.W), float64(at.H), ui.Nominal, "tui")
		if err != nil {
			continue
		}
		c.node(win, &child, res, at)
	}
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
	area := artArea(g, r)
	cols, rows := area.W, area.H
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

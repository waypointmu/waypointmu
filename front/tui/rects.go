// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// NodeRect is where one widget of a window was drawn, in head cells.
type NodeRect struct {
	Window string
	Node   ui.NodeID
	Rect   Rect
}

// innerRect is a window's content area and whether it has a border: tiled windows under an LCARS
// frame are borderless (the frame is their chrome), every other window has a one-cell border.
func innerRect(sc Scene, v wm.View, lcars bool) (Rect, bool) {
	r := rect(v.Box)
	if v.Surface == wm.Tile && sc.Frame != nil && lcars || isLayer(v.Root) {
		return r, false
	}
	return Rect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}, true
}

// solveWindow lays a window's tree out in its content area for the terminal.
func solveWindow(v wm.View, inner Rect) (ui.LayoutResult, error) {
	return ui.Solve(v.Root, float64(inner.W), float64(inner.H), ui.Nominal, "tui")
}

// WidgetRects lists the drawn rectangle of every node of the given widget kind, in drawing order
// (windows in z-order, nodes depth first), with the same rules Compose uses. A host uses it to put
// its own view where a tree has a placeholder (wpmu's text view on a pack's textport).
func WidgetRects(sc Scene, widget string) []NodeRect {
	lcars := newPalette(sc.Theme, sc.State).lcars
	var out []NodeRect
	for _, v := range sc.Views {
		r := rect(v.Box)
		if r.W < 1 || r.H < 1 || v.Root == nil {
			continue
		}
		inner, _ := innerRect(sc, v, lcars)
		if inner.W < 1 || inner.H < 1 {
			continue
		}
		if isCmcpTree(v.Root) { // the CMCP arranger's placement (arrange.go)
			lay := arrangeCmcp(v.Root, inner, int(sc.Head.H), lcars)
			if widget == "textport" && lay.hasTxt {
				if nr := lay.text.intersect(inner); nr.W > 0 && nr.H > 0 {
					out = append(out, NodeRect{Window: v.Window, Node: lay.node, Rect: nr})
				}
				continue
			}
			for _, p := range lay.leaves {
				if p.n.Widget == widget {
					if nr := p.r.intersect(inner); nr.W > 0 && nr.H > 0 {
						out = append(out, NodeRect{Window: v.Window, Node: p.n.ID, Rect: nr})
					}
				}
			}
			continue
		}
		res, err := solveWindow(v, inner)
		if err != nil {
			continue
		}
		var walk func(n *ui.Node)
		walk = func(n *ui.Node) {
			b, ok := res[n.ID]
			if !ok {
				return
			}
			nr := Rect{inner.X + b.Col, inner.Y + b.Row, b.Cols, b.Rows}.intersect(inner)
			if nr.W <= 0 || nr.H <= 0 {
				return
			}
			if n.Widget == widget {
				out = append(out, NodeRect{Window: v.Window, Node: n.ID, Rect: nr})
			}
			for _, k := range n.Children {
				walk(k)
			}
		}
		walk(v.Root)
	}
	return out
}

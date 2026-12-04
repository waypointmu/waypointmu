// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"math"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Hit-testing, z-order and mouse drags in Go (16 2.14; 19 2.6, 2.7), so both front ends and every
// script answer "what is under the pointer" the same way and a drag behaves the same in the GUI
// and in a terminal. Coordinates are cells on one head (fractions allowed: a GUI passes px divided
// by its cell size).

// Zones of a window under the pointer.
const (
	ZoneBody    = "body"
	ZoneTitle   = "title"   // drag to move a float or re-dock a docked panel
	ZoneDivider = "divider" // a dock's inner edge: drag to change its depth
	// edges and corners of a float: n, s, e, w, ne, nw, se, sw
)

// Hit is one window under a point, with the zone of it the point is in and the topmost node
// (and element, for the window model's) there.
type Hit struct {
	Window  string      `json:"window"`
	Key     string      `json:"key"`
	Zone    string      `json:"zone"`
	Edge    string      `json:"edge,omitempty"` // a docked window's edge
	Node    ui.NodeID   `json:"node,omitempty"`
	Element string      `json:"element,omitempty"`
	Nodes   []ui.NodeID `json:"-"` // every node under the point, topmost first
}

// HitTest lists the windows under a point on a head, topmost first. A layer window (the main
// area's elements over the output) counts only where one of its nodes is; corners win over edges
// and a dock's divider over its body.
func (w *WM) HitTest(head string, x, y float64) ([]Hit, error) {
	h, ok := w.heads[head]
	if !ok {
		return nil, errors.New("wm: no head " + head)
	}
	a, err := w.Arrange(head)
	if err != nil {
		return nil, err
	}
	var out []Hit
	for i := len(a.Windows) - 1; i >= 0; i-- {
		p := a.Windows[i]
		b := p.Box
		if p.Hidden || x < b.X || y < b.Y || x >= b.X+b.W || y >= b.Y+b.H {
			continue
		}
		win := w.windows[p.Window]
		if win == nil {
			continue
		}
		hit := Hit{Window: p.Window, Key: w.PanelKey(win), Zone: ZoneBody, Edge: p.Edge}
		hit.Nodes = w.nodesAt(win, h, b, x, y)
		if len(hit.Nodes) > 0 {
			hit.Node = hit.Nodes[0]
			if name, ok := strings.CutPrefix(string(hit.Node), "e:"); ok {
				hit.Element = name
			}
		}
		if p.Spec.Role == "layer" {
			if hit.Node == "" {
				continue // transparent where it has nothing
			}
			out = append(out, hit)
			continue
		}
		hit.Zone = zoneOf(p, x, y)
		out = append(out, hit)
	}
	return out, nil
}

func zoneOf(p Placement, x, y float64) string {
	b, sp := p.Box, p.Spec
	resizable := sp.Resizable == nil || *sp.Resizable
	movable := sp.Movable == nil || *sp.Movable
	left, right := x < b.X+1, x >= b.X+b.W-1
	top, bottom := y < b.Y+1, y >= b.Y+b.H-1
	switch p.Surface {
	case Dock:
		edge := p.Edge
		if edge == "" {
			edge = sp.Dock
		}
		if resizable && ((edge == "right" && left) || (edge == "left" && right) || (edge == "bottom" && top) || (edge == "top" && bottom)) {
			return ZoneDivider
		}
		if top && movable {
			return ZoneTitle
		}
		return ZoneBody
	case Float, Overlay:
		edges := resizable && (sp.Chrome == "" || sp.Chrome == "border")
		titled := movable && (sp.Chrome == "" || sp.Chrome == "title")
		if edges {
			switch {
			case top && left:
				return "nw"
			case top && right:
				return "ne"
			case bottom && left:
				return "sw"
			case bottom && right:
				return "se"
			}
		}
		if top && titled {
			return ZoneTitle
		}
		if edges {
			switch {
			case top:
				return "n"
			case bottom:
				return "s"
			case left:
				return "w"
			case right:
				return "e"
			}
		}
	}
	return ZoneBody
}

// nodesAt is every node of a window's tree under the point, topmost first: later siblings over
// earlier ones, children over their parents. Clickthrough elements are skipped.
func (w *WM) nodesAt(win *Window, h *HeadInfo, box Rect, x, y float64) []ui.NodeID {
	ts, ok := w.o.Trees.Tree(win.Tree)
	if !ok || ts.Root == nil {
		return nil
	}
	res, err := ui.Solve(ts.Root, box.W, box.H, headMetrics(h), h.Front)
	if err != nil {
		return nil
	}
	lx, ly := x-box.X, y-box.Y
	var under []ui.NodeID
	var walk func(n *ui.Node)
	walk = func(n *ui.Node) {
		b, ok := res[n.ID]
		if !ok {
			return
		}
		if n != ts.Root && lx >= b.X && ly >= b.Y && lx < b.X+b.W && ly < b.Y+b.H && !w.clickthrough(n.ID) {
			under = append(under, n.ID)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(ts.Root)
	for i, j := 0, len(under)-1; i < j; i, j = i+1, j-1 {
		under[i], under[j] = under[j], under[i]
	}
	return under
}

func (w *WM) clickthrough(id ui.NodeID) bool {
	name, ok := strings.CutPrefix(string(id), "e:")
	if !ok || w.els == nil {
		return false
	}
	el := w.els.els[name]
	if el == nil {
		return false
	}
	b, _ := el.Props["clickthrough"].(bool)
	return b
}

// At lists the elements under a point given in px on a head, topmost first (children before
// their parents), those owner may see.
func (e *Elements) At(owner ui.Owner, head string, px, py float64) ([]string, error) {
	if e.dirty {
		e.render()
	}
	h, err := e.w.pickHead(head)
	if err != nil {
		return nil, err
	}
	if h.ID == "" {
		return nil, errors.New("wm: no head is attached")
	}
	m := headMetrics(h)
	hits, err := e.w.HitTest(h.ID, px/m.CellW, py/m.CellH)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, hit := range hits {
		for _, n := range hit.Nodes {
			name, ok := strings.CutPrefix(string(n), "e:")
			if el := e.els[name]; ok && el != nil && e.w.mayTouch(owner, el.Owner) {
				out = append(out, name)
			}
		}
		// a window element after its contents
		if name, ok := strings.CutPrefix(hit.Window, "el:"); ok && e.els[name] != nil && e.w.mayTouch(owner, e.els[name].Owner) {
			out = append(out, name)
		}
	}
	return out, nil
}

// Drag is a mouse drag on a head: a float moved or resized, a dock's divider moved, or a docked
// panel's title dragged to another edge or out to float. Every step applies live to the head's
// profile; Cancel brings back the layout from before the drag exactly; End keeps it.
type Drag struct {
	w      *WM
	head   string
	Hit    Hit
	Action string // move | resize | depth | redock
	Target string // redock: left | right | top | bottom | float ("" no change)
	x0, y0 float64
	orig   Rect
	snap   *Profile
	done   bool
}

// Float minimum while resizing (19 4.2: 12 columns, 3 rows).
const minFloatW, minFloatH = 12, 3

// BeginDrag starts a drag at a point: the topmost window there decides what it does.
func (w *WM) BeginDrag(head string, x, y float64) (*Drag, error) {
	hits, err := w.HitTest(head, x, y)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, errors.New("wm: nothing to drag there")
	}
	hit := hits[0]
	win := w.windows[hit.Window]
	if win == nil || win.Spec.ID == ConsoleID || win.Spec.Role == "layer" {
		return nil, errors.New("wm: nothing to drag there")
	}
	a, _ := w.Arrange(head)
	var pl Placement
	for _, p := range a.Windows {
		if p.Window == hit.Window {
			pl = p
		}
	}
	d := &Drag{w: w, head: head, Hit: hit, x0: x, y0: y, orig: pl.Box, snap: w.Profile(head).Clone()}
	switch {
	case hit.Zone == ZoneDivider:
		d.Action = "depth"
	case hit.Zone == ZoneTitle && pl.Surface == Dock:
		d.Action = "redock"
	case hit.Zone == ZoneTitle:
		d.Action = "move"
	case hit.Zone != ZoneBody:
		d.Action = "resize"
	default:
		return nil, errors.New("wm: that part of the window does not drag")
	}
	return d, nil
}

// Move follows the pointer; it returns the window's box (cells) after this step.
func (d *Drag) Move(x, y float64) (Rect, error) {
	if d.done {
		return Rect{}, errors.New("wm: the drag is over")
	}
	h := d.w.heads[d.head]
	if h == nil {
		return Rect{}, errors.New("wm: the head went away")
	}
	dx, dy := x-d.x0, y-d.y0
	r := d.orig
	switch d.Action {
	case "move":
		r.X = math.Min(math.Max(r.X+dx, 0), math.Max(h.W-r.W, 0))
		r.Y = math.Min(math.Max(r.Y+dy, 0), math.Max(h.H-r.H, 0))
		return r, d.float(h, r, "move")
	case "resize":
		z := d.Hit.Zone
		if strings.Contains(z, "w") {
			nx := math.Min(math.Max(r.X+dx, 0), r.X+r.W-minFloatW)
			r.W += r.X - nx
			r.X = nx
		}
		if strings.Contains(z, "e") {
			r.W = math.Min(math.Max(r.W+dx, minFloatW), h.W-r.X)
		}
		if strings.Contains(z, "n") {
			ny := math.Min(math.Max(r.Y+dy, 0), r.Y+r.H-minFloatH)
			r.H += r.Y - ny
			r.Y = ny
		}
		if strings.Contains(z, "s") {
			r.H = math.Min(math.Max(r.H+dy, minFloatH), h.H-r.Y)
		}
		return r, d.float(h, r, "resize")
	case "depth":
		whole, depth := h.W, 0.0
		switch d.Hit.Edge {
		case "left":
			depth = x + 1 - r.X
		case "right":
			depth = r.X + r.W - x
		case "top":
			whole, depth = h.H, y+1-r.Y
		case "bottom":
			whole, depth = h.H, r.Y+r.H-y
		}
		floor := float64(consoleMinW)
		if d.Hit.Edge == "top" || d.Hit.Edge == "bottom" {
			floor = consoleMinH
		}
		depth = math.Round(math.Min(math.Max(depth, 3), math.Max(whole-floor, 3)))
		if err := d.w.UserPlace(d.head, d.Hit.Key, "depth", depth); err != nil {
			return r, err
		}
		switch d.Hit.Edge {
		case "left", "right":
			if d.Hit.Edge == "right" {
				r.X = r.X + r.W - depth
			}
			r.W = depth
		default:
			if d.Hit.Edge == "bottom" {
				r.Y = r.Y + r.H - depth
			}
			r.H = depth
		}
		return r, nil
	case "redock":
		switch {
		case x < h.W*0.15:
			d.Target = "left"
		case x >= h.W*0.85:
			d.Target = "right"
		case y < h.H*0.15:
			d.Target = "top"
		case y >= h.H*0.85:
			d.Target = "bottom"
		default:
			d.Target = "float"
		}
		return r, nil
	}
	return r, nil
}

func (d *Drag) float(h *HeadInfo, r Rect, detail string) error {
	if h.W <= 0 || h.H <= 0 {
		return errors.New("wm: the head has no size")
	}
	p := d.w.Profile(d.head)
	p.FloatAt(d.Hit.Key, Rect{r.X / h.W, r.Y / h.H, r.W / h.W, r.H / h.H}, r)
	d.w.emit(Event{Kind: "panel", Head: d.head, Window: d.Hit.Window, Key: d.Hit.Key, Detail: detail, ByUser: true})
	return nil
}

// End keeps the result (a re-dock is applied now).
func (d *Drag) End() error {
	if d.done {
		return nil
	}
	d.done = true
	if d.Action != "redock" || d.Target == "" || d.Target == d.Hit.Edge {
		return nil
	}
	if d.Target == "float" {
		h := d.w.heads[d.head]
		if h == nil {
			return errors.New("wm: the head went away")
		}
		return d.w.UserPlace(d.head, d.Hit.Key, "float", Rect{0.25, 0.25, 0.5, 0.5})
	}
	return d.w.UserPlace(d.head, d.Hit.Key, "dock", d.Target)
}

// Cancel restores the layout from before the drag exactly (Esc during a drag, 19 2.7).
func (d *Drag) Cancel() {
	if d.done {
		return
	}
	d.done = true
	*d.w.Profile(d.head) = *d.snap
	d.w.emit(Event{Kind: "panel", Head: d.head, Window: d.Hit.Window, Key: d.Hit.Key, Detail: "move", ByUser: true})
}

// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/waypointmu/waypointmu/ui"
)

// How elements reach the heads: as ui trees in WM windows, rebuilt after each change (once per
// batch) and patched where they differ from what was sent. Constraints go into the nodes' layout
// as given (normalised), so every head solves them at its own size: px in the GUI, cells in a
// terminal (16 4.2).

type renderState struct {
	trees map[string]string            // WM window id -> ui tree
	last  map[string]map[string]string // WM window id -> child node id -> JSON sent
	order map[string][]string          // WM window id -> child ids sent
	own   bool                         // the model is closing a window itself
}

// elWinID is a window element's WM window; mainWinFor an owner's layer over the main area.
func elWinID(name string) string       { return "el:" + name }
func mainWinFor(owner ui.Owner) string { return "elmain:" + string(owner) }
func nodeOfEl(name string) ui.NodeID   { return ui.NodeID("e:" + name) }
func ptrTo[T any](v T) *T              { return &v }
func (e *Elements) byZ(names []string) []*Element {
	out := make([]*Element, 0, len(names))
	for _, n := range names {
		if el := e.els[n]; el != nil {
			out = append(out, el)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Z < out[j].Z })
	return out
}

// renderHooks adjust a kind's node (a gauge's fill, a button's state).
var renderHooks = map[string]func(e *Elements, el *Element, n *ui.Node){}

// render brings the WM windows up to date with the elements.
func (e *Elements) render() {
	e.dirty = false
	want := map[string]bool{}
	mains := map[ui.Owner][]*ui.Node{}
	var owners []ui.Owner
	for _, el := range e.byZ(e.roots) {
		if el.Provider != "" {
			continue // drawn by the model that holds it
		}
		if el.spec.Window {
			id := elWinID(el.Name)
			want[id] = true
			e.syncWindow(id, el.Owner, e.windowSpec(el), e.windowRoot(el), el)
			continue
		}
		if _, ok := mains[el.Owner]; !ok {
			owners = append(owners, el.Owner)
		}
		mains[el.Owner] = append(mains[el.Owner], e.node(el, ""))
	}
	for o, px := range e.reserved { // an owner may keep room before it draws anything there
		if _, ok := mains[o]; !ok && px != [4]int{} {
			owners = append(owners, o)
			mains[o] = nil
		}
	}
	slices.Sort(owners)
	for _, o := range owners {
		id := mainWinFor(o)
		want[id] = true
		root := &ui.Node{ID: "layer", Widget: "layer", Layout: ui.Layout{Dir: "abs"}, Children: mains[o]}
		if px, ok := e.reserved[o]; ok {
			inset := map[string]ui.Value{}
			for i, side := range reserveSides {
				inset[side] = float64(px[i])
			}
			root.Props = map[string]ui.Value{"inset": inset}
		}
		e.syncWindow(id, o, WindowSpec{ID: id, Surface: Float, At: &Point{X: "0", Y: "0"}, Size: Size{W: "100%", H: "100%"},
			Snap: ptrTo(false), Role: "layer"}, root, nil)
	}
	for id := range e.rs.trees {
		if !want[id] {
			if win, ok := e.w.windows[id]; ok {
				e.rs.own = true
				_ = e.w.close(win)
				e.rs.own = false
			}
			delete(e.rs.trees, id)
			delete(e.rs.last, id)
			delete(e.rs.order, id)
		}
	}
	e.autoSave()
	e.visibility()
}

// windowSpec is a window element's WM window.
func (e *Elements) windowSpec(el *Element) WindowSpec {
	str := func(p string) string { s, _ := e.value(el, p).(string); return s }
	set := func(p string) string { s, _ := el.Props[p].(string); return s }
	b := func(p string) bool { v, _ := e.value(el, p).(bool); return v }
	spec := WindowSpec{ID: elWinID(el.Name), Title: str("title"), Surface: Surface(str("surface")), Dock: str("dock"),
		TabGroup: str("tabGroup"), Closable: ptrTo(b("closable")), Label: str("label"), Role: str("role")}
	if el.Kind == "dialog" {
		spec.Surface = Overlay
		spec.Closable = ptrTo(true)
	}
	switch spec.Surface {
	case Dock:
		if spec.Dock == "" {
			spec.Dock = "right"
		}
		if spec.Dock == "left" || spec.Dock == "right" {
			spec.Size.W = set("width")
		} else {
			spec.Size.H = set("height")
		}
	case Float, Overlay:
		spec.Size = Size{W: set("width"), H: set("height")}
		if x, y := set("x"), set("y"); x != "" || y != "" {
			spec.At = &Point{X: or(x, "0"), Y: or(y, "0")}
		}
	case Tab:
		spec.Surface = Dock
		if spec.Dock == "" {
			spec.Dock = "right"
		}
		if spec.TabGroup == "" {
			spec.TabGroup = "el:" + el.Name
		}
	}
	if hooks, ok := windowHooks[el.Kind]; ok {
		hooks(e, el, &spec)
	}
	return spec
}

// windowHooks adjust a window kind's spec (an adjustable's lock style).
var windowHooks = map[string]func(e *Elements, el *Element, spec *WindowSpec){}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// windowRoot is a window element's tree: a layer holding its children by their constraints.
func (e *Elements) windowRoot(el *Element) *ui.Node {
	n := &ui.Node{ID: "layer", Widget: "layer", Layout: ui.Layout{Dir: "abs"}, Props: map[string]ui.Value{}}
	if bg, ok := el.Props["bg"].(string); ok {
		n.Props["bg"] = bg
	}
	// its menu: the owner's items, then an adjustable's own (lock, minimise, attach, styles)
	var menu []ui.Value
	if own, ok := el.Props["menu"].([]ui.Value); ok {
		menu = append(menu, own...)
	}
	if adj := e.AdjustableMenu(el); adj != nil {
		if len(menu) > 0 {
			menu = append(menu, map[string]ui.Value{"separator": true})
		}
		menu = append(menu, adj...)
	}
	if len(menu) > 0 {
		n.Props["menu"] = menu
		n.On = map[string]ui.Action{"menu": {Callback: "el:" + el.Name + ":menu"}}
	}
	for _, c := range e.byZ(el.Kids) {
		n.Children = append(n.Children, e.node(c, ""))
	}
	return n
}

// node is one element (and its children) as a widget node. box is its parent's box axis ("row",
// "col") or "" for placement by its own constraints.
func (e *Elements) node(el *Element, box string) *ui.Node {
	n := &ui.Node{ID: nodeOfEl(el.Name), Widget: el.spec.Widget, Props: map[string]ui.Value{}}
	send := func(p PropSpec) {
		if p.Widget == "-" || p.ReadOnly {
			return
		}
		v, ok := el.Props[p.Name]
		if !ok {
			v = p.Default
		}
		if v == nil {
			return
		}
		key := p.Name
		if p.Widget != "" {
			key = p.Widget
		}
		n.Props[key] = v
	}
	for _, p := range commonElementProps {
		send(p)
	}
	for _, p := range el.spec.Props {
		send(p)
	}
	if h := renderHooks[el.Kind]; h != nil {
		h(e, el, n)
	}
	e.applyStates(el, n)
	bindNode(el, n)
	n.Layout = e.layoutOf(el, box)
	e.drawnInto(el, n)
	if el.spec.Container {
		if el.spec.Box != "" {
			n.Layout.Dir = el.spec.Box
			for _, k := range el.Kids {
				if c := e.els[k]; c != nil {
					n.Children = append(n.Children, e.node(c, el.spec.Box))
				}
			}
		} else {
			n.Layout.Dir = "abs"
			for _, c := range e.byZ(el.Kids) {
				n.Children = append(n.Children, e.node(c, ""))
			}
		}
	}
	w, _ := ui.Lookup(el.spec.Widget)
	_, hasMenu := el.Props["menu"]
	for _, ev := range el.spec.Events {
		if !w.AcceptsEvent(ev) {
			continue
		}
		always := (ev == "menu" && hasMenu) || (ev == "change" && el.Kind == "editor") || (ev == "submit" && el.Kind == "input") ||
			(ev == "click" && el.Kind == "button")
		if !always && !e.listened(el.Name, ev) {
			continue
		}
		if n.On == nil {
			n.On = map[string]ui.Action{}
		}
		a := ui.Action{Callback: "el:" + el.Name + ":" + ev}
		if ev == "click" && el.Kind == "button" {
			if cmd, _ := el.Props["command"].(string); cmd != "" {
				a.Command = cmd
			}
		}
		n.On[ev] = a
	}
	return n
}

// layoutOf places an element in its parent: by its constraints, or along an hbox or vbox by its
// stretch factor and policies (Geyser: fixed keeps its own size, the rest share by stretch).
func (e *Elements) layoutOf(el *Element, box string) ui.Layout {
	str := func(p string) string { s, _ := e.value(el, p).(string); return s }
	num := func(p string) float64 { f, _ := e.value(el, p).(float64); return f }
	fr := func(f float64) string {
		if f <= 0 {
			return "0px"
		}
		return ui.Length{Fr: f}.String()
	}
	l := ui.Layout{}
	switch box {
	case "row":
		l.W = fr(num("stretch"))
		if str("hPolicy") == "fixed" {
			l.W = str("width")
		}
		if str("vPolicy") == "fixed" {
			l.H = str("height")
		}
	case "col":
		l.H = fr(num("vstretch"))
		if str("vPolicy") == "fixed" {
			l.H = str("height")
		}
		if str("hPolicy") == "fixed" {
			l.W = str("width")
		}
	default:
		l.X, l.Y, l.W, l.H = str("x"), str("y"), str("width"), str("height")
	}
	if b, _ := el.Props["hidden"].(bool); b {
		l.Hidden = true
	}
	return l
}

// syncWindow opens the WM window or patches its tree to root, and keeps its spec, hidden and
// minimised state in line with the element (el nil for a main layer).
func (e *Elements) syncWindow(id string, owner ui.Owner, spec WindowSpec, root *ui.Node, el *Element) {
	w := e.w
	enc := map[string]string{}
	var order []string
	for _, c := range root.Children {
		b, _ := json.Marshal(c)
		enc[string(c.ID)] = string(b)
		order = append(order, string(c.ID))
	}
	rp, _ := json.Marshal(root.Props)
	enc["\x00root"] = string(rp)
	sp, _ := json.Marshal(spec)
	enc["\x00spec"] = string(sp)
	tree, open := e.rs.trees[id]
	win := w.windows[id]
	if open && (win == nil || win.Tree != tree) {
		open = false
	}
	if !open {
		if win != nil { // the id is taken by a window of the same owner from before: replace it
			e.rs.own = true
			_ = w.close(win)
			e.rs.own = false
		}
		nw, err := w.OpenWindow(owner, spec, root)
		if err != nil {
			return
		}
		e.rs.trees[id], e.rs.last[id], e.rs.order[id] = nw.Tree, enc, order
		win = nw
	} else {
		last := e.rs.last[id]
		if enc["\x00spec"] != last["\x00spec"] {
			_ = w.Op(owner, id, "spec", spec)
		}
		var ps []ui.Patch
		if !slices.Equal(order, e.rs.order[id]) {
			ps = append(ps, ui.Patch{Op: ui.OpReplace, Node: root.ID, Sub: root})
		} else {
			if enc["\x00root"] != last["\x00root"] {
				for k, v := range root.Props {
					ps = append(ps, ui.Patch{Op: ui.OpSetProp, Node: root.ID, Prop: k, Value: v})
				}
			}
			for _, c := range root.Children {
				if enc[string(c.ID)] != last[string(c.ID)] {
					ps = append(ps, ui.Patch{Op: ui.OpReplace, Node: c.ID, Sub: c})
				}
			}
		}
		if len(ps) > 0 {
			if err := w.Patch(owner, tree, ps); err != nil {
				return
			}
		}
		e.rs.last[id], e.rs.order[id] = enc, order
	}
	if el == nil {
		return
	}
	hidden, _ := el.Props["hidden"].(bool)
	switch {
	case hidden && !win.Hidden:
		_ = w.Op(owner, id, "hide", nil)
	case !hidden && win.Hidden:
		_ = w.Op(owner, id, "show", nil)
	}
	mini, _ := el.Props["minimised"].(bool)
	switch {
	case mini && !win.Minimised:
		win.Minimised = true
	case !mini && win.Minimised:
		win.Minimised = false
	}
}

// --- geometry ---

// Geometry is where an element is on one head: px from the head's top-left corner and the cells
// a terminal draws.
type Geometry struct {
	Head   string  `json:"head"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"width"`
	H      float64 `json:"height"`
	Col    int     `json:"col"`
	Row    int     `json:"row"`
	Cols   int     `json:"cols"`
	Rows   int     `json:"rows"`
	Shown  bool    `json:"shown"`
	Window string  `json:"window"`
}

// virtualHead answers geometry when no display is attached: a 1600 x 896 px GUI.
var virtualHead = HeadInfo{ID: "", Front: "gui", W: 200, H: 56}

// head picks a head: the one named, else the first GUI head, else the first head, else the
// virtual one (16 4.2: pixel getters answer for the GUI head when there is one).
func (w *WM) pickHead(id string) (*HeadInfo, error) {
	if id != "" {
		h, ok := w.heads[id]
		if !ok {
			return nil, fmt.Errorf("wm: no head %q", id)
		}
		return h, nil
	}
	ids := make([]string, 0, len(w.heads))
	for hid := range w.heads {
		ids = append(ids, hid)
	}
	sort.Strings(ids)
	for _, hid := range ids {
		if w.heads[hid].Front == "gui" {
			return w.heads[hid], nil
		}
	}
	if len(ids) > 0 {
		return w.heads[ids[0]], nil
	}
	v := virtualHead
	return &v, nil
}

func headMetrics(h *HeadInfo) ui.Metrics {
	m := ui.Metrics{CellW: h.CellW, CellH: h.CellH}
	if m.CellW <= 0 {
		m.CellW = ui.Nominal.CellW
	}
	if m.CellH <= 0 {
		m.CellH = ui.Nominal.CellH
	}
	return m
}

// windowBox is where a WM window is on a head, in cells; false when the head does not show it.
func (w *WM) windowBox(h *HeadInfo, id string) (Rect, bool) {
	if h.ID == "" { // virtual head: the window's own spec against the whole area
		win := w.windows[id]
		if win == nil || win.Hidden || win.Minimised {
			return Rect{}, false
		}
		area := Rect{0, 0, h.W, h.H}
		sp := win.Spec
		wd, ht := length(sp.Size.W, h.W, true, h.W*0.25), length(sp.Size.H, h.H, false, h.H*0.25)
		switch sp.Surface {
		case Dock:
			switch sp.Dock {
			case "left":
				return Rect{0, 0, wd, h.H}, true
			case "top":
				return Rect{0, 0, h.W, ht}, true
			case "bottom":
				return Rect{0, h.H - ht, h.W, ht}, true
			}
			return Rect{h.W - wd, 0, wd, h.H}, true
		case Float, Overlay:
			if sp.Size.W == "" {
				wd = h.W * 0.5
			}
			if sp.Size.H == "" {
				ht = h.H * 0.5
			}
			x, y := (h.W-wd)/2, (h.H-ht)/2
			if sp.At != nil {
				x, y = length(sp.At.X, h.W, true, x), length(sp.At.Y, h.H, false, y)
			}
			return Rect{x, y, wd, ht}, true
		}
		return area, true
	}
	a, err := w.Arrange(h.ID)
	if err != nil {
		return Rect{}, false
	}
	for _, p := range a.Windows {
		if p.Window == id {
			return p.Box, !p.Hidden
		}
	}
	return Rect{}, false
}

// Layout is where an element is on a head ("" the GUI head, else the first; with none attached,
// a nominal 1600 x 896 px display).
func (e *Elements) Layout(owner ui.Owner, name, head string) (Geometry, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return Geometry{}, err
	}
	if e.dirty {
		e.render()
	}
	h, err := e.w.pickHead(head)
	if err != nil {
		return Geometry{}, err
	}
	return e.geometry(el, h), nil
}

func (e *Elements) geometry(el *Element, h *HeadInfo) Geometry {
	if el.Provider != "" {
		return e.providedGeometry(el, h)
	}
	g := Geometry{Head: h.ID}
	r := el
	for r.Parent != "" {
		r = e.els[r.Parent]
	}
	winID := mainWinFor(r.Owner)
	if r.spec.Window {
		winID = elWinID(r.Name)
	}
	g.Window = winID
	box, ok := e.w.windowBox(h, winID)
	if !ok {
		return g
	}
	m := headMetrics(h)
	if el == r && r.spec.Window {
		return fillGeometry(g, box, ui.Box{W: box.W, H: box.H, PW: box.W * m.CellW, PH: box.H * m.CellH}, m, e.Shown(el.Name))
	}
	tree, ok := e.w.o.Trees.Tree(e.rs.trees[winID])
	if !ok {
		return g
	}
	res, err := ui.Solve(tree.Root, box.W, box.H, m, h.Front)
	if err != nil {
		return g
	}
	b, ok := res[nodeOfEl(el.Name)]
	if !ok {
		return g
	}
	return fillGeometry(g, box, b, m, e.Shown(el.Name))
}

func fillGeometry(g Geometry, box Rect, b ui.Box, m ui.Metrics, shown bool) Geometry {
	g.X, g.Y = box.X*m.CellW+b.PX, box.Y*m.CellH+b.PY
	g.W, g.H = b.PW, b.PH
	x0, y0 := box.X+b.X, box.Y+b.Y
	g.Col, g.Row = int(math.Round(x0)), int(math.Round(y0))
	g.Cols, g.Rows = int(math.Round(x0+b.W))-g.Col, int(math.Round(y0+b.H))-g.Row
	g.Shown = shown
	return g
}

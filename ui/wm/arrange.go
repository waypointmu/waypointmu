// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"sort"

	"github.com/waypointmu/waypointmu/ui"
)

// tileHoldsTextport reports whether one of the named windows shows a tree with a textport.
func (w *WM) tileHoldsTextport(ids []string) bool {
	var has func(n *ui.Node) bool
	has = func(n *ui.Node) bool {
		if n == nil {
			return false
		}
		if n.Widget == "textport" {
			return true
		}
		return slices.ContainsFunc(n.Children, has)
	}
	for _, id := range ids {
		if win, ok := w.windows[id]; ok {
			if tr, ok := w.o.Trees.Tree(win.Tree); ok && has(tr.Root) {
				return true
			}
		}
	}
	return false
}

// Rect is a box in cells.
type Rect struct {
	X, Y, W, H float64
}

func (r Rect) round() Rect {
	x, y := math.Round(r.X), math.Round(r.Y)
	return Rect{X: x, Y: y, W: math.Round(r.X+r.W) - x, H: math.Round(r.Y+r.H) - y}
}

// Placement is where one window lands on one head.
type Placement struct {
	Window  string     `json:"window"`
	Surface Surface    `json:"surface"` // after fallback for this head
	Box     Rect       `json:"box"`
	Layer   int        `json:"layer"` // 0 tiles and docks, 1 floats, 2 overlays, 3 fullscreen
	Z       int        `json:"z"`
	Hidden  bool       `json:"hidden,omitempty"`
	Reason  string     `json:"reason,omitempty"` // minimised | below-min | tab | covered | other-screen | hosted
	TabOf   string     `json:"tabOf,omitempty"`  // the active window of its tab group
	Edge    string     `json:"edge,omitempty"`   // a docked window's edge (left, right, top, bottom)
	Tabs    []string   `json:"tabs,omitempty"`   // a docked window's slot when it holds several: their window ids, in order
	Spec    WindowSpec `json:"-"`                // the spec after this head's variants
	// Role is the spec's role: a head draws a "layer" window see-through over the main area,
	// with no chrome, never as a panel.
	Role string `json:"role,omitempty"`
}

// Arrangement is one head's view of the current screen.
type Arrangement struct {
	Head    string      `json:"head"`
	Screen  string      `json:"screen"`
	Frame   Rect        `json:"frame"`   // the whole area when the screen has a frame, else zero
	Content Rect        `json:"content"` // inside the frame
	Windows []Placement `json:"windows"` // drawing order: layer, then z
	Focus   string      `json:"focus,omitempty"`
}

// supported reports whether a head can present a surface.
func supported(h *HeadInfo, s Surface) bool {
	switch h.Front {
	case "gui":
		return true
	case "tui":
		return s != OSWindow
	case "reader":
		return s == Tile || s == Tab || s == Overlay || s == Fullscreen
	case "headless":
		return s == Tile
	}
	return s != OSWindow
}

// fallback walks window -> float -> dock -> tile until the head supports the surface. A tab or
// an overlay a head cannot show becomes a tile.
func fallback(h *HeadInfo, s Surface) Surface {
	chain := []Surface{OSWindow, Float, Dock, Tile}
	start := -1
	for i, c := range chain {
		if c == s {
			start = i
		}
	}
	if start < 0 {
		if supported(h, s) {
			return s
		}
		return Tile
	}
	for _, c := range chain[start:] {
		if supported(h, c) {
			return c
		}
	}
	return Tile
}

// variantKeys are the variant names that apply to a head, weakest first: the size class, the
// front end, then capability names the head supports.
func variantKeys(h *HeadInfo, keys []string) []string {
	var out []string
	if h.W > 0 && h.W < 100 {
		out = append(out, "narrow")
	}
	if h.W >= 160 {
		out = append(out, "wide")
	}
	out = append(out, h.Front)
	sort.Strings(keys)
	for _, k := range keys {
		switch k {
		case "narrow", "wide", "gui", "tui", "reader", "headless":
			continue
		}
		if h.Supports != nil && h.Supports(k) {
			out = append(out, k)
		}
	}
	return out
}

// effectiveSpec layers a head's variants over a window spec.
func effectiveSpec(h *HeadInfo, s WindowSpec) WindowSpec {
	if len(s.Variants) == 0 {
		return s
	}
	out := s
	for _, k := range variantKeys(h, slicesKeys(s.Variants)) {
		v, ok := s.Variants[k]
		if !ok {
			continue
		}
		if v.Surface != "" {
			out.Surface = v.Surface
		}
		if v.Dock != "" {
			out.Dock = v.Dock
		}
		if v.Title != "" {
			out.Title = v.Title
		}
		if v.TabGroup != "" {
			out.TabGroup = v.TabGroup
		}
		if v.Size != (Size{}) {
			out.Size = v.Size
		}
		if v.Min != (Size{}) {
			out.Min = v.Min
		}
		if v.At != nil {
			out.At = v.At
		}
	}
	return out
}

func slicesKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func length(s string, parent float64, horizontal bool, def float64) float64 {
	if s == "" {
		return def
	}
	l, err := ui.ParseLength(s)
	if err != nil || l.Auto || l.Fr != 0 {
		return def
	}
	return l.Cells(parent, horizontal)
}

// Console minimum: the game text keeps at least this much of a screen's tiling area.
const consoleMinW, consoleMinH = 20, 3

// Arrange places the windows of a head's current screen.
func (w *WM) Arrange(headID string) (Arrangement, error) {
	h, ok := w.heads[headID]
	if !ok {
		return Arrangement{}, fmt.Errorf("wm: no head %q", headID)
	}
	scr := w.screens[h.Current]
	if scr == nil {
		scr = w.screens["main"]
	}
	a := Arrangement{Head: headID, Screen: scr.Name, Focus: h.Focus}
	area := Rect{0, 0, h.W, h.H}
	content := area
	if scr.Frame != "" {
		in := w.Theme().Inset
		if h.W < 60 {
			in = w.Theme().NarrowInset
		}
		a.Frame = area
		content = Rect{area.X + in[0], area.Y + in[1], max(area.W-in[0]-in[2], 0), max(area.H-in[1]-in[3], 0)}
	}
	a.Content = content

	// The windows of this screen, plus the console (it belongs to every screen).
	var wins []*Window
	for id, win := range w.windows {
		if id == ConsoleID || win.Screen == scr.Name {
			wins = append(wins, win)
		}
	}
	sort.Slice(wins, func(i, j int) bool { return wins[i].seq < wins[j].seq })
	specs := map[string]WindowSpec{}
	for _, win := range wins {
		sp := effectiveSpec(h, win.Spec)
		sp.Surface = fallback(h, sp.Surface)
		if win.Spec.ID == ConsoleID && sp.Surface != Tile && sp.Surface != Dock {
			sp.Surface = Tile
		}
		if win.Maximised && sp.Surface != Tile {
			sp.Surface = Fullscreen
		}
		specs[win.Spec.ID] = sp
	}
	place := map[string]*Placement{}
	add := func(win *Window, sp WindowSpec) *Placement {
		p := &Placement{Window: win.Spec.ID, Surface: sp.Surface, Z: win.Z, Spec: sp, Role: sp.Role}
		place[win.Spec.ID] = p
		return p
	}

	// Tab groups of floats and tiles: only the most recently raised member shows; docks are
	// grouped by the resolver (place.go) with the head's profile.
	active := map[string]*Window{}
	for _, win := range wins {
		sp := specs[win.Spec.ID]
		g := sp.TabGroup
		if g == "" || win.Minimised || sp.Surface == Dock {
			continue
		}
		if cur, ok := active[g]; !ok || win.Z > cur.Z {
			active[g] = win
		}
	}

	rest := content
	var tiles []*Window
	var floats, overlays, fulls []*Window
	var docked []PanelInput
	dockWin := map[string]*Window{}
	for _, win := range wins {
		sp := specs[win.Spec.ID]
		if win.Hosted() {
			p := add(win, sp)
			p.Hidden, p.Reason = true, ReasonHosted
			continue
		}
		if win.Minimised || win.Hidden {
			p := add(win, sp)
			p.Hidden, p.Reason = true, "minimised"
			if win.Hidden {
				p.Reason = "hidden"
			}
			continue
		}
		if g := sp.TabGroup; g != "" && sp.Surface != Dock && active[g] != nil && active[g] != win {
			p := add(win, sp)
			p.Hidden, p.Reason, p.TabOf = true, "tab", active[g].Spec.ID
			continue
		}
		switch sp.Surface {
		case Dock:
			key := w.PanelKey(win)
			dockWin[key] = win
			docked = append(docked, w.panelInput(win, sp, rest))
		case Float:
			if _, _, _, _, placed := w.profiles[headID].Where(w.PanelKey(win)); placed {
				// the user placed it: the resolver puts it where they did (a dock or their float)
				key := w.PanelKey(win)
				dockWin[key] = win
				in := w.panelInput(win, sp, rest)
				in.Proposal.Surface = Float
				docked = append(docked, in)
				continue
			}
			floats = append(floats, win)
		case OSWindow:
			floats = append(floats, win)
		case Overlay:
			overlays = append(overlays, win)
		case Fullscreen:
			fulls = append(fulls, win)
		default:
			tiles = append(tiles, win)
		}
	}
	if len(docked) > 0 {
		res := Resolve(Head{W: rest.W, H: rest.H, Front: h.Front}, w.profiles[headID], docked,
			ResolveOptions{Policy: w.o.Policy, Budget: w.o.Budget, Focused: w.panelKeyOf(h.Focus), NoSmall: w.o.NoSmallHeads})
		groupShown := map[string]string{}
		for key, pl := range res.Places {
			if !pl.Hidden {
				for _, k := range pl.Tabs {
					groupShown[k] = dockWin[key].Spec.ID
				}
			}
		}
		for key, win := range dockWin {
			pl := res.Places[key]
			p := add(win, specs[win.Spec.ID])
			if pl.Hidden {
				p.Hidden, p.Reason = true, pl.Reason
				if pl.Reason == "tab" {
					p.TabOf = groupShown[key]
				}
				continue
			}
			p.Box = Rect{rest.X + pl.Box.X, rest.Y + pl.Box.Y, pl.Box.W, pl.Box.H}
			if pl.Float {
				p.Surface, p.Layer = Float, 1
			}
			if pl.Drawer {
				p.Layer = 2
			}
			if pl.Edge != "" {
				p.Spec.Dock, p.Edge = pl.Edge, pl.Edge
			}
			for _, k := range pl.Tabs {
				if tw := dockWin[k]; tw != nil {
					p.Tabs = append(p.Tabs, tw.Spec.ID)
				}
			}
		}
		c := res.Centre
		rest = Rect{rest.X + c.X, rest.Y + c.Y, c.W, c.H}
	}

	// The tiling root: the screen's order first, then any other tiles; the console is always in,
	// except on a screen whose tile list leaves it out while naming a window that holds a textport:
	// its owner shows the game text there (a screen's game-output panel), so the console
	// tile would only repeat it.
	order := []*Window{}
	seen := map[string]bool{}
	if len(scr.Tile) > 0 && !slices.Contains(scr.Tile, ConsoleID) && w.tileHoldsTextport(scr.Tile) {
		for _, t := range tiles {
			if t.Spec.ID == ConsoleID {
				p := add(t, specs[t.Spec.ID])
				p.Hidden, p.Reason = true, "textport"
				seen[ConsoleID] = true
			}
		}
	}
	for _, id := range scr.Tile {
		for _, t := range tiles {
			if t.Spec.ID == id && !seen[id] {
				order = append(order, t)
				seen[id] = true
			}
		}
	}
	for _, t := range tiles {
		if !seen[t.Spec.ID] {
			order = append(order, t)
			seen[t.Spec.ID] = true
		}
	}
	if len(order) > 0 {
		dir := "col"
		if scr.TileDir == "row" {
			dir = "row"
		}
		root := &ui.Node{ID: "tile.root", Widget: "stack", Layout: ui.Layout{Dir: dir}}
		for _, t := range order {
			sp := specs[t.Spec.ID]
			l := ui.Layout{}
			if dir == "row" {
				l.W, l.MinW = sp.Size.W, sp.Min.W
			} else {
				l.H, l.MinH = sp.Size.H, sp.Min.H
			}
			if t.Spec.ID == ConsoleID && l.MinH == "" && dir == "col" {
				l.MinH = fmt.Sprintf("%dc", consoleMinH)
			}
			root.Children = append(root.Children, &ui.Node{ID: ui.NodeID("w:" + t.Spec.ID), Widget: "box", Layout: l})
		}
		res, err := ui.Solve(root, rest.W, rest.H, ui.Nominal, h.Front)
		if err != nil {
			return Arrangement{}, err
		}
		for _, t := range order {
			p := add(t, specs[t.Spec.ID])
			b, ok := res[ui.NodeID("w:"+t.Spec.ID)]
			if !ok {
				p.Hidden, p.Reason = true, "below-min"
				continue
			}
			p.Box = Rect{rest.X + b.X, rest.Y + b.Y, b.W, b.H}
		}
	}

	// Floats: their position or centred, clamped inside the content, snapped to edges.
	var placedFloats []Rect
	sort.Slice(floats, func(i, j int) bool { return floats[i].Z < floats[j].Z })
	for _, f := range floats {
		sp := specs[f.Spec.ID]
		p := add(f, sp)
		p.Layer = 1
		bw := min(length(sp.Size.W, content.W, true, content.W*0.4), content.W)
		bh := min(length(sp.Size.H, content.H, false, content.H*0.4), content.H)
		x, y := content.X+(content.W-bw)/2, content.Y+(content.H-bh)/2
		if sp.At != nil {
			x = content.X + length(sp.At.X, content.W, true, x-content.X)
			y = content.Y + length(sp.At.Y, content.H, false, y-content.Y)
		}
		x = min(max(x, content.X), content.X+content.W-bw)
		y = min(max(y, content.Y), content.Y+content.H-bh)
		r := Rect{x, y, bw, bh}
		if sp.Snap == nil || *sp.Snap {
			r = snap(r, content, placedFloats)
		}
		p.Box = r
		placedFloats = append(placedFloats, r)
	}
	// Overlays: centred, 60% x 50% unless sized, never more than 90% (the console stays visible).
	for _, o := range overlays {
		sp := specs[o.Spec.ID]
		p := add(o, sp)
		p.Layer = 2
		bw := min(length(sp.Size.W, content.W, true, content.W*0.6), content.W*0.9)
		bh := min(length(sp.Size.H, content.H, false, content.H*0.5), content.H*0.9)
		p.Box = Rect{content.X + (content.W-bw)/2, content.Y + (content.H-bh)/2, bw, bh}
	}
	// Fullscreen: the topmost takes the whole head; everything else is covered.
	if len(fulls) > 0 {
		sort.Slice(fulls, func(i, j int) bool { return fulls[i].Z < fulls[j].Z })
		for i, f := range fulls {
			p := add(f, specs[f.Spec.ID])
			p.Layer = 3
			p.Box = area
			if i < len(fulls)-1 {
				p.Hidden, p.Reason = true, "covered"
			}
		}
		for id, p := range place {
			if p.Layer < 3 && !p.Hidden {
				_ = id
				p.Hidden, p.Reason = true, "covered"
			}
		}
	}

	for _, p := range place {
		if !p.Hidden {
			p.Box = p.Box.round()
		}
		a.Windows = append(a.Windows, *p)
	}
	sort.Slice(a.Windows, func(i, j int) bool {
		x, y := a.Windows[i], a.Windows[j]
		if x.Layer != y.Layer {
			return x.Layer < y.Layer
		}
		if x.Z != y.Z {
			return x.Z < y.Z
		}
		return x.Window < y.Window
	})
	return a, nil
}

// snapDist is how close (in cells) a float edge must be to snap.
const snapDist = 2

// snap moves a float flush with a content edge or another float's edge when it is within
// snapDist cells of it.
func snap(r, area Rect, others []Rect) Rect {
	type edge struct{ at float64 }
	xs := []float64{area.X, area.X + area.W}
	ys := []float64{area.Y, area.Y + area.H}
	for _, o := range others {
		xs = append(xs, o.X, o.X+o.W)
		ys = append(ys, o.Y, o.Y+o.H)
	}
	best := func(pos, size float64, lines []float64, lo, hi float64) float64 {
		d, out := snapDist+1.0, pos
		for _, l := range lines {
			for _, cand := range []float64{l, l - size} {
				if dd := math.Abs(cand - pos); dd <= snapDist && dd < d {
					d, out = dd, cand
				}
			}
		}
		return min(max(out, lo), hi-size)
	}
	r.X = best(r.X, r.W, xs, area.X, area.X+area.W)
	r.Y = best(r.Y, r.H, ys, area.Y, area.Y+area.H)
	return r
}

// View is one window's content as a head sees it: its tree with the head's variants applied.
type View struct {
	Placement
	Title string   `json:"title"`
	Owner ui.Owner `json:"owner"`
	Root  *ui.Node `json:"root"`
}

// Views returns the arrangement with each visible window's tree, variants applied for the head.
func (w *WM) Views(headID string) (Arrangement, []View, *ui.Node, error) {
	a, err := w.Arrange(headID)
	if err != nil {
		return a, nil, nil, err
	}
	h := w.heads[headID]
	var out []View
	for _, p := range a.Windows {
		if p.Hidden {
			continue
		}
		win := w.windows[p.Window]
		tr, ok := w.o.Trees.Tree(win.Tree)
		if !ok {
			continue
		}
		out = append(out, View{Placement: p, Title: p.Spec.Title, Owner: win.Owner, Root: applyVariants(h, tr.Root)})
	}
	var frame *ui.Node
	if scr := w.screens[a.Screen]; scr != nil && scr.Frame != "" {
		if tr, ok := w.o.Trees.Tree(scr.Frame); ok {
			frame = applyVariants(h, tr.Root)
		}
	}
	return a, out, frame, nil
}

// applyVariants returns a copy of root with each node's "variants" prop resolved for the head:
// matching variants override props, and {"visible": false} hides the node.
func applyVariants(h *HeadInfo, root *ui.Node) *ui.Node {
	c := root.Clone()
	var visit func(n *ui.Node)
	visit = func(n *ui.Node) {
		if vs, ok := n.Props["variants"].(map[string]ui.Value); ok {
			for _, k := range variantKeys(h, slicesKeys(vs)) {
				over, ok := vs[k].(map[string]ui.Value)
				if !ok {
					continue
				}
				for pk, pv := range over {
					if pk == "visible" {
						if b, ok := pv.(bool); ok {
							if !b && n.Widget == "textport" {
								TextportWarn("ui: textport " + string(n.ID) + ": visible false ignored (SPEC 3.2.13: the textport is always drawn)")
								continue
							}
							n.Layout.Hidden = !b
						}
						continue
					}
					if n.Props == nil {
						n.Props = map[string]ui.Value{}
					}
					n.Props[pk] = pv
				}
			}
			n.Props = maps.Clone(n.Props)
			delete(n.Props, "variants")
		}
		if n.Widget == "textport" && n.Layout.Hidden {
			TextportWarn("ui: textport " + string(n.ID) + ": hidden layout ignored (SPEC 3.2.13: the textport is always drawn)")
			n.Layout.Hidden = false
		}
		for _, k := range n.Children {
			visit(k)
		}
	}
	visit(c)
	return c
}

// TextportWarn receives one warning per attempt to hide a textport (SPEC 3.2.13: the textport is
// always drawn, so the host draws it anyway). The default writes to the standard log.
var TextportWarn = func(msg string) { log.Print(msg) }

// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Length is a parsed layout length (docs/design/04-widget-display-standard.md section 2):
// a sum of terms in c, px, %, abstract units (a bare number), or a single fr or auto.
type Length struct {
	Terms   []Term
	Fr      float64 // > 0 for "2fr"
	Auto    bool    // "auto"
	FromEnd bool    // x/y with a leading minus: measured from the far edge
}

// Term is one summand of a Length.
type Term struct {
	Val  float64
	Unit string // "c", "px", "%", "u" (abstract unit)
}

// IsZero reports an empty length (unset).
func (l Length) IsZero() bool { return len(l.Terms) == 0 && l.Fr == 0 && !l.Auto }

// ParseLength parses "12c", "120px", "30%", "2fr", "auto", "100%-20px", "50%+2c", "-10c", "16".
func ParseLength(s string) (Length, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Length{}, nil
	}
	if s == "auto" {
		return Length{Auto: true}, nil
	}
	if f, ok := strings.CutSuffix(s, "fr"); ok {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || v <= 0 {
			return Length{}, fmt.Errorf("ui: bad length %q", s)
		}
		return Length{Fr: v}, nil
	}
	var l Length
	if strings.HasPrefix(s, "-") {
		l.FromEnd = true
	}
	i := 0
	for i < len(s) {
		sign := 1.0
		switch s[i] {
		case '+':
			i++
		case '-':
			sign = -1
			i++
		default:
			if i > 0 {
				return Length{}, fmt.Errorf("ui: bad length %q", s)
			}
		}
		j := i
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.') {
			j++
		}
		if j == i {
			return Length{}, fmt.Errorf("ui: bad length %q", s)
		}
		v, err := strconv.ParseFloat(s[i:j], 64)
		if err != nil {
			return Length{}, fmt.Errorf("ui: bad length %q", s)
		}
		k := j
		for k < len(s) && s[k] != '+' && s[k] != '-' {
			k++
		}
		unit := s[j:k]
		switch unit {
		case "c", "px", "%", "u": // "u" may be written: layouts do ("48u")
		case "":
			unit = "u"
		default:
			return Length{}, fmt.Errorf("ui: bad unit %q in %q", unit, s)
		}
		l.Terms = append(l.Terms, Term{Val: sign * v, Unit: unit})
		i = k
	}
	return l, nil
}

// Metrics are the pixel size of one cell. The nominal 8 x 16 is used when unknown.
type Metrics struct{ CellW, CellH float64 }

// Nominal is the default cell size.
var Nominal = Metrics{CellW: 8, CellH: 16}

func (m Metrics) norm() Metrics {
	if m.CellW <= 0 {
		m.CellW = Nominal.CellW
	}
	if m.CellH <= 0 {
		m.CellH = Nominal.CellH
	}
	return m
}

// cells evaluates the fixed and percentage terms in fractional cells along one axis.
// parent is the parent's content size in cells; cellPx the pixel size of a cell on that
// axis; abstract how many abstract units make a cell (8 wide, 16 tall).
func (l Length) cells(parent, cellPx, abstract float64) float64 {
	var c float64
	for _, t := range l.Terms {
		switch t.Unit {
		case "c":
			c += t.Val
		case "px":
			c += t.Val / cellPx
		case "%":
			c += t.Val / 100 * parent
		case "u":
			c += t.Val / abstract
		}
	}
	return c
}

func (l Length) pctOnly() bool {
	return len(l.Terms) > 0 && func() bool {
		for _, t := range l.Terms {
			if t.Unit != "%" {
				return false
			}
		}
		return true
	}()
}

// Box is where a node landed: fractional cells, the rounded cell edges a terminal draws,
// and pixels for the GUI.
type Box struct {
	X, Y, W, H           float64 // cells, fractional
	Col, Row, Cols, Rows int     // rounded edges: children tile with no gaps
	PX, PY, PW, PH       float64 // pixels
	Overflow             bool    // content does not fit: the node scrolls (or clips, by its overflow)
	Reflowed             bool    // a row whose minimums did not fit, laid out as a column
	Overlay              bool    // drawn over its parent (dialogs)
}

// Layout is the solver's result.
type LayoutResult map[NodeID]Box

// Solve lays out root in a surface of w x h cells for a front end ("gui", "tui" or "").
// Hidden nodes, and nodes whose only list excludes the front end, get no box.
func Solve(root *Node, w, h float64, m Metrics, front string) (LayoutResult, error) {
	m = m.norm()
	s := solver{m: m, front: front, out: LayoutResult{}}
	if err := s.place(root, 0, 0, w, h); err != nil {
		return nil, err
	}
	return s.out, nil
}

type solver struct {
	m     Metrics
	front string
	out   LayoutResult
}

func (s *solver) eff(n *Node) Layout {
	l := n.Layout
	var o *Layout
	switch s.front {
	case "gui":
		o = l.GUI
	case "tui":
		o = l.TUI
	}
	if o != nil {
		for _, f := range []struct{ dst, src *string }{{&l.Dir, &o.Dir}, {&l.X, &o.X}, {&l.Y, &o.Y}, {&l.W, &o.W}, {&l.H, &o.H}, {&l.MinW, &o.MinW}, {&l.MinH, &o.MinH}, {&l.MaxW, &o.MaxW}, {&l.MaxH, &o.MaxH}, {&l.Gap, &o.Gap}, {&l.Pad, &o.Pad}, {&l.Overflow, &o.Overflow}, {&l.Basis, &o.Basis}, {&l.Justify, &o.Justify}, {&l.Align, &o.Align}, {&l.AlignSelf, &o.AlignSelf}} {
			if *f.src != "" {
				*f.dst = *f.src
			}
		}
		if o.Grow != 0 {
			l.Grow = o.Grow
		}
		if o.Shrink != nil {
			l.Shrink = o.Shrink
		}
		if o.Wrap {
			l.Wrap = true
		}
		if o.Weight != 0 {
			l.Weight = o.Weight
		}
		if o.Cols != 0 {
			l.Cols = o.Cols
		}
		if o.Hidden {
			l.Hidden = true
		}
		if o.Order != 0 {
			l.Order = o.Order
		}
	}
	return l
}

func (s *solver) visible(n *Node) bool {
	l := s.eff(n)
	if l.Hidden || condHidden(n) {
		return false
	}
	if len(l.Only) > 0 && s.front != "" {
		return slices.Contains(l.Only, s.front)
	}
	return s.front != "tui" || !terminalHides(n)
}

// condHidden reports a node whose condition (show_if, what "if" compiles to) is false.
func condHidden(n *Node) bool {
	v, ok := n.Props["show_if"].(bool)
	return ok && !v && n.Widget != "textport"
}

// CondHidden reports a node its condition hides: a head neither draws nor reads it.
func CondHidden(n *Node) bool { return condHidden(n) }

func (s *solver) record(n *Node, x, y, w, h float64, flags Box) {
	b := flags
	b.X, b.Y, b.W, b.H = x, y, math.Max(w, 0), math.Max(h, 0)
	b.Col, b.Row = int(math.Round(x)), int(math.Round(y))
	b.Cols = int(math.Round(x+b.W)) - b.Col
	b.Rows = int(math.Round(y+b.H)) - b.Row
	b.PX, b.PY, b.PW, b.PH = x*s.m.CellW, y*s.m.CellH, b.W*s.m.CellW, b.H*s.m.CellH
	s.out[n.ID] = b
}

func (s *solver) length(str string) (Length, error) { return ParseLength(str) }

// axis helpers: horizontal = cells wide, CellW px per cell, 8 abstract units per cell.
func (s *solver) hx(l Length, parent float64) float64 { return l.cells(parent, s.m.CellW, 8) }
func (s *solver) vy(l Length, parent float64) float64 { return l.cells(parent, s.m.CellH, 16) }

func (s *solver) place(n *Node, x, y, w, h float64) error {
	l := s.eff(n)
	flags := Box{}
	pad, err := s.length(l.Pad)
	if err != nil {
		return err
	}
	px, py := s.hx(pad, w), s.vy(pad, h)
	cx, cy, cw, ch := x+px, y+py, math.Max(w-2*px, 0), math.Max(h-2*py, 0)
	if s.front == "tui" {
		il, it, ir, ib := PartInset(n)
		cx, cy = cx+float64(il), cy+float64(it)
		cw, ch = math.Max(cw-float64(il+ir), 0), math.Max(ch-float64(it+ib), 0)
	}

	var kids, overlays []*Node
	for _, c := range n.Children {
		if !s.visible(c) {
			continue
		}
		if c.Widget == "dialog" {
			overlays = append(overlays, c)
		} else {
			kids = append(kids, c)
		}
	}
	sort.SliceStable(kids, func(i, j int) bool { return s.eff(kids[i]).Order < s.eff(kids[j]).Order })

	switch dir := l.Dir; {
	case len(kids) == 0:
	case s.wraps(n):
		s.placeWrap(kids, cx, cy, int(math.Round(cw)))
	case dir == "abs":
		for _, c := range kids {
			if err := s.placeAbs(c, cx, cy, cw, ch); err != nil {
				return err
			}
		}
	case dir == "stack":
		for _, c := range kids {
			if err := s.place(c, cx, cy, cw, ch); err != nil {
				return err
			}
		}
	case (dir == "col" || dir == "row" || dir == "") && s.flexes(l, kids):
		ok, err := s.flex(kids, dir == "row", l, cx, cy, cw, ch)
		if err != nil {
			return err
		}
		if !ok && dir == "row" {
			flags.Reflowed = true
			if ok, err = s.flex(kids, false, l, cx, cy, cw, ch); err != nil {
				return err
			}
		}
		flags.Overflow = !ok
	case dir == "grid":
		if err := s.placeGrid(l, kids, cx, cy, cw, ch); err != nil {
			return err
		}
	default:
		row := dir == "row"
		ok, err := s.flow(kids, row, l, cx, cy, cw, ch)
		if err != nil {
			return err
		}
		if !ok && row {
			// Minimums do not fit in a row: stack into a column.
			flags.Reflowed = true
			ok, err = s.flow(kids, false, l, cx, cy, cw, ch)
			if err != nil {
				return err
			}
		}
		flags.Overflow = !ok
	}
	for _, c := range overlays {
		ow, oh := math.Min(cw, math.Max(cw*0.6, 40)), math.Min(ch, math.Max(ch*0.6, 8))
		if err := s.place(c, cx+(cw-ow)/2, cy+(ch-oh)/2, ow, oh); err != nil {
			return err
		}
		b := s.out[c.ID]
		b.Overlay = true
		s.out[c.ID] = b
	}
	s.record(n, x, y, w, h, flags)
	return nil
}

func (s *solver) placeAbs(c *Node, px0, py0, pw, ph float64) error {
	l := s.eff(c)
	var ls [4]Length
	for i, str := range []string{l.X, l.Y, l.W, l.H} {
		v, err := s.length(str)
		if err != nil {
			return err
		}
		ls[i] = v
	}
	x, y := s.hx(ls[0], pw), s.vy(ls[1], ph)
	if ls[0].FromEnd {
		x = pw + x
	}
	if ls[1].FromEnd {
		y = ph + y
	}
	w, h := pw-x, ph-y
	if !ls[2].IsZero() && !ls[2].Auto {
		w = s.hx(ls[2], pw)
		if ls[2].FromEnd { // "-20px": ends that far before the parent's far edge (Geyser)
			w = pw - x + w
		}
	}
	if !ls[3].IsZero() && !ls[3].Auto {
		h = s.vy(ls[3], ph)
		if ls[3].FromEnd {
			h = ph - y + h
		}
	}
	w, h = s.clamp(l, w, h, pw, ph)
	return s.place(c, px0+x, py0+y, w, h)
}

func (s *solver) clamp(l Layout, w, h, pw, ph float64) (float64, float64) {
	if v, _ := s.length(l.MinW); !v.IsZero() {
		w = math.Max(w, s.hx(v, pw))
	}
	if v, _ := s.length(l.MaxW); !v.IsZero() {
		w = math.Min(w, s.hx(v, pw))
	}
	if v, _ := s.length(l.MinH); !v.IsZero() {
		h = math.Max(h, s.vy(v, ph))
	}
	if v, _ := s.length(l.MaxH); !v.IsZero() {
		h = math.Min(h, s.vy(v, ph))
	}
	return w, h
}

func (s *solver) placeGrid(l Layout, kids []*Node, x, y, w, h float64) error {
	cols := l.Cols
	if cols <= 0 {
		cols = 2
	}
	rows := (len(kids) + cols - 1) / cols
	gap, err := s.length(l.Gap)
	if err != nil {
		return err
	}
	gx, gy := s.hx(gap, w), s.vy(gap, h)
	cwid := (w - gx*float64(cols-1)) / float64(cols)
	rh := (h - gy*float64(rows-1)) / float64(rows)
	for i, c := range kids {
		r, k := i/cols, i%cols
		if err := s.place(c, x+float64(k)*(cwid+gx), y+float64(r)*(rh+gy), cwid, rh); err != nil {
			return err
		}
	}
	return nil
}

type item struct {
	n              *Node
	size, min, max float64
	pct, fixed     bool
	fr             float64
	hidden         bool
	measured       bool // a terminal column's child, as tall as its content
}

// flow lays kids out along the main axis (row: x, col: y). It reports false when the
// children's minimums do not fit (the caller reflows a row or marks overflow).
// Precedence when space is short: min, max, fixed (c, px), %, fr (section 2).
func (s *solver) flow(kids []*Node, row bool, pl Layout, x, y, w, h float64) (bool, error) {
	main, cross := h, w
	if row {
		main, cross = w, h
	}
	gapL, err := s.length(pl.Gap)
	if err != nil {
		return false, err
	}
	gap := s.vy(gapL, main)
	if !row && s.front == "tui" {
		gap = wholeRows(gap)
	}
	if row {
		gap = s.hx(gapL, main)
	}
	ev := func(l Length, parent float64) float64 {
		if row {
			return s.hx(l, parent)
		}
		return s.vy(l, parent)
	}
	items := make([]*item, len(kids))
	weighted := row && s.front == "tui" && slices.ContainsFunc(kids, func(c *Node) bool { return s.eff(c).Weight > 0 })
	for i, c := range kids {
		cl := s.eff(c)
		sz, mn, mx := cl.H, cl.MinH, cl.MaxH
		if row {
			sz, mn, mx = cl.W, cl.MinW, cl.MaxW
		}
		it := &item{n: c, max: math.Inf(1)}
		sl, err := s.length(sz)
		if err != nil {
			return false, err
		}
		if v, err := s.length(mn); err != nil {
			return false, err
		} else if !v.IsZero() {
			it.min = ev(v, main)
		}
		if v, err := s.length(mx); err != nil {
			return false, err
		} else if !v.IsZero() {
			it.max = ev(v, main)
		}
		natural, measured := 0, false
		if !row && s.front == "tui" && cl.Weight == 0 && (sl.IsZero() || sl.Auto || s.wraps(c)) {
			// in a terminal a child is as tall as its content, where that can be told
			natural, measured = s.naturalRows(c, int(math.Round(cross)))
		}
		cols, hasCols := 0, false
		if weighted {
			cols, hasCols = s.partCols(c)
		}
		switch {
		case hasCols:
			it.size = float64(cols)
			it.fixed = true
		case measured:
			it.size = math.Min(math.Max(float64(natural), it.min), it.max)
			it.fixed, it.measured = true, true
		case sl.Fr > 0:
			it.fr = sl.Fr
		case sl.IsZero() || sl.Auto:
			it.fr = 1 // auto and unset share the free space (content size is a front-end matter)
			if cl.Weight > 0 {
				it.fr = cl.Weight
			}
		default:
			it.size = math.Min(math.Max(ev(sl, main), it.min), it.max)
			it.pct = sl.pctOnly()
			it.fixed = !it.pct
		}
		items[i] = it
	}
	vis := func() []*item {
		var v []*item
		for _, it := range items {
			if !it.hidden {
				v = append(v, it)
			}
		}
		return v
	}
	// a child with nothing to show takes no row, and no gap either
	gaps := func() (n int) {
		for _, it := range vis() {
			if !it.measured || it.size > 0 {
				n++
			}
		}
		return max(n-1, 0)
	}
	avail := func() float64 { return main - gap*float64(gaps()) }
	sum := func(pred func(*item) bool) (t float64) {
		for _, it := range vis() {
			if pred(it) {
				t += it.size
			}
		}
		return
	}
	mins := func() (t float64) {
		for _, it := range vis() {
			t += it.min
		}
		return
	}
	// Collapsible nodes hide first when space is short.
	for sum(func(it *item) bool { return it.fixed || it.pct })+mins() > avail() || mins() > avail() {
		hid := false
		for _, item := range slices.Backward(items) {
			if !item.hidden && s.eff(item.n).Collapse {
				item.hidden, hid = true, true
				break
			}
		}
		if !hid {
			break
		}
	}
	fits := mins() <= avail()+1e-9
	if row && !fits {
		return false, nil
	}
	// Content that is taller than a terminal's box is cut at the bottom, whole rows at a time:
	// shared out, the shortage would take single rows (a gauge) out of the middle.
	if !row && s.front == "tui" && !slices.ContainsFunc(vis(), func(it *item) bool { return !it.measured || it.min > 0 }) &&
		sum(func(*item) bool { return true }) > avail() {
		gap = 0
		if over := sum(func(*item) bool { return true }) - main; over <= 0 {
			gap = wholeRows(s.vy(gapL, main))
			for gap > 0 && avail() < sum(func(*item) bool { return true }) {
				gap--
			}
		}
		left := main - gap*float64(gaps())
		for _, it := range vis() {
			it.size = math.Min(it.size, math.Max(left, 0))
			left -= it.size
		}
	}
	// Shrink % then fixed toward their minimums if the fixed part does not fit.
	for _, kind := range []func(*item) bool{func(it *item) bool { return it.pct }, func(it *item) bool { return it.fixed }} {
		over := sum(func(it *item) bool { return it.fixed || it.pct }) - avail()
		if over <= 0 {
			break
		}
		var room float64
		for _, it := range vis() {
			if kind(it) {
				room += it.size - it.min
			}
		}
		if room <= 0 {
			continue
		}
		f := math.Min(over/room, 1)
		for _, it := range vis() {
			if kind(it) {
				it.size -= (it.size - it.min) * f
			}
		}
	}
	free := avail() - sum(func(it *item) bool { return it.fixed || it.pct })
	var frs float64
	for _, it := range vis() {
		if it.fr > 0 {
			frs += it.fr
		}
	}
	for _, it := range vis() {
		if it.fr > 0 {
			sz := 0.0
			if free > 0 && frs > 0 {
				sz = free * it.fr / frs
			}
			it.size = math.Min(math.Max(sz, it.min), it.max)
		}
	}
	total := sum(func(*item) bool { return true }) + gap*float64(gaps())
	pos := 0.0
	for _, it := range vis() {
		cl := s.eff(it.n)
		var cw, chh float64
		if row {
			cw, chh = s.clamp(cl, it.size, cross, main, cross)
			cw = it.size
			if v, _ := s.length(cl.H); !v.IsZero() && !v.Auto && v.Fr == 0 {
				chh = math.Min(math.Max(s.vy(v, cross), 0), cross)
			}
			if err := s.place(it.n, x+pos, y, cw, chh); err != nil {
				return false, err
			}
		} else {
			cw, chh = s.clamp(cl, cross, it.size, cross, main)
			chh = it.size
			if v, _ := s.length(cl.W); !v.IsZero() && !v.Auto && v.Fr == 0 {
				cw = math.Min(math.Max(s.hx(v, cross), 0), cross)
			}
			if err := s.place(it.n, x, y+pos, cw, chh); err != nil {
				return false, err
			}
		}
		if it.measured && it.size <= 0 {
			continue
		}
		pos += it.size + gap
	}
	return fits && total <= main+1e-9, nil
}

// Cells resolves a single length against a parent size in cells, along the horizontal or the
// vertical axis (pixels convert with the nominal cell size). fr and auto resolve to 0: they only
// mean something among siblings, which Solve handles.
func (l Length) Cells(parent float64, horizontal bool) float64 {
	if horizontal {
		return l.cells(parent, Nominal.CellW, 8)
	}
	return l.cells(parent, Nominal.CellH, 16)
}

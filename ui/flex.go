// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"math"
	"slices"
)

// Flex rows and columns (docs/design/41-component-system.md section 4): CSS flexbox's rules for
// grow, shrink, basis, justify, align and wrap, in cells.

// flexes reports whether a row or column is solved as flex.
func (s *solver) flexes(l Layout, kids []*Node) bool {
	if l.Justify != "" || l.Align != "" || l.Wrap {
		return true
	}
	return slices.ContainsFunc(kids, func(c *Node) bool {
		k := s.eff(c)
		return k.Grow != 0 || k.Shrink != nil || k.Basis != "" || k.AlignSelf != ""
	})
}

const maxFactor = 1e6

type flexItem struct {
	n                    *Node
	l                    Layout
	base, size, min, max float64
	grow, shrink         float64
	cross                float64 // natural or explicit size across the line
	explicit, knownCross bool
	frozen               bool
}

// natural is a child's content size in cells along one axis; ok is false for what has none of its
// own (a gauge's width, a list's height).
func (s *solver) natural(c *Node, row bool, cross int) (float64, bool) {
	if row {
		if w := s.textCells(c); w > 0 {
			return float64(w), true
		}
		return 0, c.Widget == "label" || c.Widget == "text"
	}
	rows, ok := s.naturalRows(c, max(cross, 1))
	return float64(rows), ok
}

// fixed is an explicit length that does not depend on siblings.
func (s *solver) fixed(str string, horizontal bool, parent float64) (float64, bool, error) {
	v, err := s.length(str)
	if err != nil || v.IsZero() || v.Auto || v.Fr > 0 {
		return 0, false, err
	}
	if horizontal {
		return s.hx(v, parent), true, nil
	}
	return s.vy(v, parent), true, nil
}

func (s *solver) flexItem(c *Node, row bool, main, cross float64) (*flexItem, error) {
	l := s.eff(c)
	// bounded: sums of huge factors are infinite, and the sizes then not numbers
	it := &flexItem{n: c, l: l, max: math.Inf(1), grow: clampTo(l.Grow, 0, maxFactor), shrink: 1}
	if l.Shrink != nil {
		it.shrink = clampTo(*l.Shrink, 0, maxFactor)
	}
	size, mn, mx, csize := l.H, l.MinH, l.MaxH, l.W
	if row {
		size, mn, mx, csize = l.W, l.MinW, l.MaxW, l.H
	}
	if v, ok, err := s.fixed(mn, row, main); err != nil {
		return nil, err
	} else if ok {
		it.min = v
	}
	if v, ok, err := s.fixed(mx, row, main); err != nil {
		return nil, err
	} else if ok {
		it.max = v
	}
	sl, err := s.length(size)
	if err != nil {
		return nil, err
	}
	share := l.Weight
	if sl.Fr > 0 {
		share = sl.Fr
	}
	share = math.Min(share, maxFactor)
	basis := l.Basis
	if basis == "" && !sl.IsZero() && !sl.Auto && sl.Fr == 0 {
		basis = size
	}
	v, ok, err := s.fixed(basis, row, main)
	switch {
	case err != nil:
		return nil, err
	case ok:
		it.base = v
	case share > 0:
		if it.grow == 0 {
			it.grow = share
		}
	default:
		if n, known := s.natural(c, row, int(math.Round(cross))); known {
			it.base = n
		} else if it.grow == 0 {
			it.grow = 1
		}
	}
	if v, ok, err := s.fixed(csize, !row, cross); err != nil {
		return nil, err
	} else if ok {
		it.cross, it.explicit, it.knownCross = v, true, true
	} else if n, known := s.natural(c, !row, int(math.Round(main))); known {
		it.cross, it.knownCross = n, true
	}
	return it, nil
}

func clampTo(v, lo, hi float64) float64 { return math.Max(math.Min(v, hi), lo) }

// resolve sets the sizes of one line: spare cells by grow, missing ones by shrink times basis.
func resolveFlex(line []*flexItem, room float64) {
	sum := 0.0
	for _, it := range line {
		it.size = clampTo(it.base, it.min, it.max)
		sum += it.size
		it.frozen = false
	}
	growing := room > sum
	for range line {
		free, weights := room, 0.0
		for _, it := range line {
			if it.frozen {
				free -= it.size
				continue
			}
			free -= clampTo(it.base, it.min, it.max)
			if growing {
				weights += it.grow
			} else {
				weights += it.shrink * it.base
			}
		}
		if weights <= 0 || growing && free <= 0 || !growing && free >= 0 {
			return
		}
		again := false
		for _, it := range line {
			if it.frozen {
				continue
			}
			w := it.grow
			if !growing {
				w = it.shrink * it.base
			}
			want := clampTo(it.base, it.min, it.max) + free*w/weights
			it.size = clampTo(want, it.min, it.max)
			if it.size != want {
				it.frozen, again = true, true
			}
		}
		if !again {
			return
		}
	}
}

// flexLines breaks items into lines that fit main; one line without wrap.
func flexLines(items []*flexItem, wrap bool, main, gap float64) (lines [][]*flexItem) {
	if !wrap {
		return [][]*flexItem{items}
	}
	used, from := 0.0, 0
	for i, it := range items {
		w := clampTo(it.base, it.min, it.max)
		if i > from && used+gap+w > main+1e-9 {
			lines = append(lines, items[from:i])
			from, used = i, 0
		}
		if i > from {
			used += gap
		}
		used += w
	}
	return append(lines, items[from:])
}

// justified is where the first child starts and the extra space between two, given the spare.
func justified(how string, spare float64, n int) (start, between float64) {
	spare = math.Max(spare, 0)
	switch how {
	case "center":
		return spare / 2, 0
	case "end":
		return spare, 0
	case "space-between":
		if n > 1 {
			return 0, spare / float64(n-1)
		}
	case "space-around":
		return spare / float64(n) / 2, spare / float64(n)
	case "space-evenly":
		return spare / float64(n+1), spare / float64(n+1)
	}
	return 0, 0
}

// flex places kids along a row or column. It reports false when a row's minimums do not fit (the
// caller lays it out as a column) or the content runs past the box.
func (s *solver) flex(kids []*Node, row bool, pl Layout, x, y, w, h float64) (bool, error) {
	main, cross := h, w
	if row {
		main, cross = w, h
	}
	gl, err := s.length(pl.Gap)
	if err != nil {
		return false, err
	}
	gap, lineGap := s.vy(gl, main), s.hx(gl, cross)
	if row {
		gap, lineGap = s.hx(gl, main), s.vy(gl, cross)
	}
	if s.front == "tui" {
		if row {
			lineGap = wholeRows(lineGap)
		} else {
			gap = wholeRows(gap)
		}
	}
	items := make([]*flexItem, 0, len(kids))
	for _, c := range kids {
		it, err := s.flexItem(c, row, main, cross)
		if err != nil {
			return false, err
		}
		items = append(items, it)
	}
	mins := func() (t float64) {
		for _, it := range items {
			t += it.min
		}
		return t + gap*float64(max(len(items)-1, 0))
	}
	for !pl.Wrap && mins() > main+1e-9 { // collapsible children hide first
		i := len(items) - 1
		for i >= 0 && !items[i].l.Collapse {
			i--
		}
		if i < 0 {
			break
		}
		items = slices.Delete(items, i, i+1)
	}
	if row && !pl.Wrap && mins() > main+1e-9 {
		return false, nil
	}
	lines := flexLines(items, pl.Wrap, main, gap)
	// how thick each line is: the whole box without wrap; else its tallest child, and lines of
	// unmeasured children share what is left
	thick := make([]float64, len(lines))
	unknown, used := 0, lineGap*float64(max(len(lines)-1, 0))
	for i, line := range lines {
		if !pl.Wrap {
			thick[i] = cross
			continue
		}
		for _, it := range line {
			if it.knownCross {
				thick[i] = math.Max(thick[i], it.cross)
			}
		}
		if thick[i] == 0 {
			unknown++
		}
		used += thick[i]
	}
	if pl.Wrap && unknown > 0 {
		for i := range thick {
			if thick[i] == 0 {
				thick[i] = math.Max((cross-used)/float64(unknown), 1)
			}
		}
	}
	fits, off := true, 0.0
	for i, line := range lines {
		if len(line) == 0 {
			continue
		}
		room := main - gap*float64(len(line)-1)
		resolveFlex(line, room)
		total := 0.0
		for _, it := range line {
			total += it.size
		}
		if total > room+1e-6 {
			fits = false
		}
		pos, between := justified(pl.Justify, room-total, len(line))
		for _, it := range line {
			align := pl.Align
			if it.l.AlignSelf != "" {
				align = it.l.AlignSelf
			}
			size, at := thick[i], 0.0
			if it.explicit {
				size = math.Min(it.cross, thick[i])
			}
			if align == "start" || align == "center" || align == "end" {
				if it.knownCross {
					size = math.Min(it.cross, thick[i])
				}
				switch align {
				case "center":
					at = (thick[i] - size) / 2
				case "end":
					at = thick[i] - size
				}
			}
			cx, cy, cw, ch := x+off+at, y+pos, size, it.size
			if row {
				cx, cy, cw, ch = x+pos, y+off+at, it.size, size
			}
			if err := s.place(it.n, cx, cy, cw, ch); err != nil {
				return false, err
			}
			pos += it.size + gap + between
		}
		off += thick[i] + lineGap
	}
	if pl.Wrap && off-lineGap > cross+1e-6 {
		fits = false
	}
	return fits, nil
}

// flexRows is how many terminal rows a wrapping row takes in w cells.
func (s *solver) flexRows(n *Node, l Layout, w int) (int, bool) {
	gl, err := s.length(l.Gap)
	if err != nil {
		return 0, false
	}
	var items []*flexItem
	for _, c := range n.Children {
		if !s.visible(c) {
			continue
		}
		it, err := s.flexItem(c, true, float64(w), 0)
		if err != nil {
			return 0, false
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return 0, true
	}
	rows := 0.0
	lines := flexLines(items, true, float64(w), s.hx(gl, float64(w)))
	for i, line := range lines {
		tall := 0.0
		for _, it := range line {
			if !it.knownCross {
				return 0, false
			}
			tall = math.Max(tall, it.cross)
		}
		rows += tall
		if i > 0 {
			rows += wholeRows(s.vy(gl, 0))
		}
	}
	return int(math.Ceil(rows)), true
}

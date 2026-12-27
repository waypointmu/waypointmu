// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

// Attr is a cell's text attributes.
type Attr uint8

const (
	Bold Attr = 1 << iota
	Dim
	Italic
	Underline
	Reverse
	Strike
	// Pill marks a filled control's cells: it draws as nothing, and the focus recolours it.
	Pill
)

// Cell is one terminal cell. A wide rune takes two cells: the second has Cont set and no rune.
type Cell struct {
	R      rune
	FG, BG display.RGB
	HasFG  bool
	HasBG  bool
	Attr   Attr
	Cont   bool      // the right half of a wide rune
	Node   ui.NodeID // the widget drawn here, for mouse hit-testing ("" = none)
	Window string    // the window drawn here
}

// Style is what a painter writes with.
type Style struct {
	FG, BG       display.RGB
	HasFG, HasBG bool
	Attr         Attr
}

// RuneWidth is the number of cells r takes: 0 for combining marks, 2 for East Asian wide and emoji.
// Controls and bidirectional format characters take none, so Set and Text drop them: text from a
// script or a game never reaches the terminal as a control sequence. A tab counts as a space.
func RuneWidth(r rune) int {
	switch {
	case r == '\t':
		return 1
	case r < 0x20 || r >= 0x7f && r <= 0x9f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069:
		return 0
	case r < 0x300:
		return 1
	case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200b || r == 0x200d || (r >= 0xfe00 && r <= 0xfe0f):
		return 0
	case (r >= 0x1100 && r <= 0x115f) || (r >= 0x2e80 && r <= 0xa4cf) || (r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) || (r >= 0xfe30 && r <= 0xfe6f) || (r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) || (r >= 0x1f300 && r <= 0x1f64f) || (r >= 0x1f900 && r <= 0x1f9ff) ||
		(r >= 0x20000 && r <= 0x3fffd):
		return 2
	}
	return 1
}

// TextWidth is the cell width of s.
func TextWidth(s string) int {
	n := 0
	for _, r := range s {
		n += RuneWidth(r)
	}
	return n
}

// Rect is a cell rectangle.
type Rect struct{ X, Y, W, H int }

func (r Rect) contains(x, y int) bool { return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H }

func (r Rect) intersect(o Rect) Rect {
	x0, y0 := max(r.X, o.X), max(r.Y, o.Y)
	x1, y1 := min(r.X+r.W, o.X+o.W), min(r.Y+r.H, o.Y+o.H)
	if x1 <= x0 || y1 <= y0 {
		return Rect{X: x0, Y: y0}
	}
	return Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// Buffer is a grid of cells with a clip rectangle. Later writes paint over earlier ones, so
// drawing in z-order composites windows, floats and overlays.
type Buffer struct {
	W, H  int
	Cells []Cell
	// Images are the pictures that go over some of the cells on a terminal that shows them.
	Images []MapImage
	clip   Rect
	// node and window are stamped into every cell written, for hit-testing.
	node   ui.NodeID
	window string
}

// NewBuffer returns a w x h buffer of blank cells.
func NewBuffer(w, h int) *Buffer {
	b := &Buffer{W: max(w, 0), H: max(h, 0)}
	b.Cells = make([]Cell, b.W*b.H)
	for i := range b.Cells {
		b.Cells[i].R = ' '
	}
	b.clip = Rect{0, 0, b.W, b.H}
	return b
}

// At returns the cell at x, y (a blank cell outside the buffer).
func (b *Buffer) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= b.W || y >= b.H {
		return Cell{R: ' '}
	}
	return b.Cells[y*b.W+x]
}

// Clip sets the clip rectangle (intersected with the buffer) and returns the previous one.
func (b *Buffer) Clip(r Rect) Rect {
	old := b.clip
	b.clip = r.intersect(Rect{0, 0, b.W, b.H})
	return old
}

// stamp sets the hit-test owner of following writes.
func (b *Buffer) stamp(window string, node ui.NodeID) { b.window, b.node = window, node }

// Set writes one rune at x, y. A wide rune also claims x+1; a write that would split a wide rune
// at the clip edge writes a space instead.
func (b *Buffer) Set(x, y int, r rune, st Style) int {
	w := RuneWidth(r)
	if w == 0 {
		return 0
	}
	if !b.clip.contains(x, y) {
		return w
	}
	if r == '\t' {
		r = ' '
	}
	if w == 2 && !b.clip.contains(x+1, y) {
		r, w = ' ', 1
	}
	// writing over half of an existing wide rune blanks its other half
	if c := b.At(x, y); c.Cont && x > 0 {
		b.Cells[y*b.W+x-1].R = ' '
	}
	if x+w < b.W {
		if c := b.At(x+w, y); c.Cont {
			b.Cells[y*b.W+x+w].R, b.Cells[y*b.W+x+w].Cont = ' ', false
		}
	}
	b.Cells[y*b.W+x] = Cell{R: r, FG: st.FG, BG: st.BG, HasFG: st.HasFG, HasBG: st.HasBG, Attr: st.Attr, Node: b.node, Window: b.window}
	if w == 2 {
		b.Cells[y*b.W+x+1] = Cell{Cont: true, FG: st.FG, BG: st.BG, HasFG: st.HasFG, HasBG: st.HasBG, Attr: st.Attr, Node: b.node, Window: b.window}
	}
	return w
}

// Text writes s from x, y, at most maxW cells wide (maxW <= 0: to the clip edge), and returns the
// cells used.
func (b *Buffer) Text(x, y, maxW int, s string, st Style) int {
	if maxW <= 0 {
		maxW = b.clip.X + b.clip.W - x
	}
	used := 0
	for _, r := range s {
		w := RuneWidth(r)
		if w == 0 {
			continue
		}
		if used+w > maxW {
			break
		}
		b.Set(x+used, y, r, st)
		used += w
	}
	return used
}

// Fill paints r with rune ch.
func (b *Buffer) Fill(r Rect, ch rune, st Style) {
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			b.Set(x, y, ch, st)
		}
	}
}

// String is the buffer as plain text, one line per row (trailing spaces kept), for golden tests.
func (b *Buffer) String() string {
	var sb strings.Builder
	for y := range b.H {
		for x := range b.W {
			c := b.Cells[y*b.W+x]
			if c.Cont {
				continue
			}
			sb.WriteRune(c.R)
		}
		if y < b.H-1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package cmcpcell

// The rows a host draws around a CMCP screen (wpmu's built-in client drew them in its own code;
// they live here so both CMCP clients draw them the same): the notice row at the top, the key-hint
// row at the bottom, the hit shake and its flash, and the alert edge of a room with no screen.

import (
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/front/tui/cmcpcell/layout"
)

// HintKind is the look of the key-hint row: "idle", "focus", "consent" or "notice".
type HintKind string

// WithHint returns the frame's grid with the notice row on top (when note is not empty; the
// screen is drawn one row down when h leaves room for it) and the key-hint row at the bottom,
// with the alert said in words at its right end for a red or yellow alert. The frame's text pane,
// items and boxes move down with the screen. f.Grid is returned unchanged when it already has h rows.
func WithHint(f *Frame, hint string, kind HintKind, note string, nk NoticeKind, alert string, w, h int) *layout.Grid {
	src := f.Grid
	if src.H >= h {
		return src
	}
	// the screen is drawn one row down: row 0 belongs to the notice line (theme.NoticeRows = 1)
	dy := 0
	if h-src.H >= 2 {
		dy = 1
	}
	g := layout.NewGrid(w, h)
	copy(g.Cells[dy*w:], src.Cells)
	if dy > 0 {
		f.Text.Y += dy
		for i := range f.Items {
			f.Items[i].Rect.Y += dy
		}
		for i := range f.Boxes {
			f.Boxes[i].Y += dy
		}
	}
	a := layout.Attr{FG: layout.Color{R: 200, G: 200, B: 205, Kind: layout.RGB}, BG: layout.Color{R: 30, G: 30, B: 38, Kind: layout.RGB}}
	switch kind {
	case "focus":
		a = layout.Attr{FG: layout.Color{R: 0, G: 0, B: 0, Kind: layout.RGB}, BG: layout.Color{R: 255, G: 255, B: 255, Kind: layout.RGB}, Bold: true}
	case "consent":
		a = layout.Attr{FG: layout.Color{R: 0, G: 0, B: 0, Kind: layout.RGB}, BG: layout.Color{R: 255, G: 200, B: 40, Kind: layout.RGB}, Bold: true}
	case "notice":
		a.Bold = true
	}
	if note != "" {
		// the notice line: the top row of the screen, the same in every theme
		na := layout.Attr{FG: layout.Color{R: 0, G: 0, B: 0, Kind: layout.RGB}, BG: layout.Color{R: 170, G: 200, B: 235, Kind: layout.RGB}, Bold: true}
		switch nk {
		case NoticeProgress:
			na.BG = layout.Color{R: 120, G: 170, B: 255, Kind: layout.RGB}
		case NoticeDone:
			na.BG = layout.Color{R: 110, G: 215, B: 130, Kind: layout.RGB}
		case NoticeFail:
			na.BG = layout.Color{R: 255, G: 90, B: 80, Kind: layout.RGB}
		}
		for x := range w {
			g.Set(x, 0, layout.Cell{R: ' ', A: na})
		}
		for i, r := range []rune(" " + note) {
			if i >= w {
				break
			}
			g.Set(i, 0, layout.Cell{R: r, A: na})
		}
	}
	y := h - 1
	for x := range w {
		g.Set(x, y, layout.Cell{R: ' ', A: a})
	}
	for i, r := range []rune(" " + hint) {
		if i >= w {
			break
		}
		g.Set(i, y, layout.Cell{R: r, A: a})
	}
	if al := strings.ToLower(alert); al == "red" || al == "yellow" {
		// the alert is always said in words on the host's own line, whatever the theme does with colour
		lab := " " + strings.ToUpper(al) + " ALERT "
		bg := layout.Color{R: 255, G: 60, B: 50, Kind: layout.RGB}
		if al == "yellow" {
			bg = layout.Color{R: 255, G: 200, B: 40, Kind: layout.RGB}
		}
		aa := layout.Attr{FG: layout.Color{R: 0, G: 0, B: 0, Kind: layout.RGB}, BG: bg, Bold: true}
		for i, r := range []rune(lab) {
			if x := w - len(lab) + i; x >= 0 {
				g.Set(x, y, layout.Cell{R: r, A: aa})
			}
		}
	}
	return g
}

// IdleHint is the key-hint row of a screen the keyboard is not in: the frame's header and the
// screen-wide keys.
func IdleHint(f *Frame) string {
	return f.Header() + "   F3 log   F4 screen off   F5 alert   F6 close   /cmcp keys"
}

// ScrolledHint prefixes a hint with how far the game output is scrolled back (n lines; 0: live).
func ScrolledHint(n int, hint string) string {
	if n > 0 {
		return fmt.Sprintf("SCROLLED BACK %d lines (wheel down, PgDn or End: live)   ", n) + hint
	}
	return hint
}

// ShiftGrid moves everything but the text pane, the notice row and the hint row by (dx, dy) cells:
// the frame and the widgets jitter, the text and the input line never do.
func ShiftGrid(g *layout.Grid, text Rect, dx, dy int) *layout.Grid {
	out := layout.NewGrid(g.W, g.H)
	bg := g.At(g.W/2, 2).A
	bg.Reverse, bg.Bold, bg.Underline = false, false, false
	for y := 1; y < g.H-1; y++ {
		for x := 0; x < g.W; x++ {
			out.Set(x, y, layout.Cell{R: ' ', A: layout.Attr{BG: bg.BG}})
		}
	}
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			c := g.At(x, y)
			if y == 0 || y == g.H-1 || (x >= text.X && x < text.X+text.W && y >= text.Y && y < text.Y+text.H) {
				out.Set(x, y, c)
				continue
			}
			nx, ny := x+dx, y+dy
			if nx < 0 || nx >= g.W || ny < 1 || ny >= g.H-1 || (nx >= text.X && nx < text.X+text.W && ny >= text.Y && ny < text.Y+text.H) {
				continue
			}
			out.Set(nx, ny, c)
		}
	}
	return out
}

// FlashHit writes "HIT" in reverse red on the top row of the frame (the notice row) while a hit shakes the screen.
func FlashHit(g *layout.Grid) {
	a := layout.Attr{FG: layout.Color{Kind: layout.RGB, R: 255, G: 255, B: 255}, BG: layout.Color{Kind: layout.RGB, R: 220, G: 40, B: 30}, Bold: true}
	for i, r := range []rune(" HIT ") {
		g.Set(1+i, 0, layout.Cell{R: r, A: a})
	}
}

// Ambient is the alert edge of a room, a dock or an away scene that shows no console screen (spec
// 6.17.1): Edge is the edge colour ("#rrggbb"), Label what the strip says ("YELLOW ALERT", "HIT"),
// Dim and Depth the pulse, Note the notice row and Scrolled the scrolled-back lines.
type Ambient struct {
	Edge, Label string
	Dim         bool
	Depth       float64
	Note        string
	Scrolled    int
	// Shake is the hit shake's step this frame (0, 0: none).
	DX, DY int
}

// AmbientFrame draws the alert edge into a w x h area: a strip at the top and the bottom in the alert
// colour and a bar on each side, with the text pane between them. It returns the grid and the text
// pane, or nil when the area is too small.
func AmbientFrame(w, h int, am Ambient) (*layout.Grid, Rect) {
	if h < 8 {
		return nil, Rect{}
	}
	g := layout.NewGrid(w, h)
	col := HexColor(am.Edge)
	if am.Dim {
		col = layout.Lerp(layout.Color{Kind: layout.RGB}, col, 1-am.Depth)
	}
	a := layout.Attr{FG: col, BG: layout.Color{Kind: layout.RGB}}
	// the glow: a coloured border round the output area (a strip above and below, a bar on each side); the text sits inside it
	for _, y := range []int{1, h - 2} {
		for x := range w {
			g.Set(x, y, layout.Cell{R: '▀', A: a})
		}
	}
	g.Set(0, 1, layout.Cell{R: '▀', A: a})
	for y := 2; y < h-2; y++ {
		g.Set(0, y, layout.Cell{R: '▌', A: a})
		g.Set(w-1, y, layout.Cell{R: '▐', A: a})
	}
	for i, r := range []rune(" " + am.Label + " ") {
		g.Set(2+i, 1, layout.Cell{R: r, A: layout.Attr{FG: layout.Color{Kind: layout.RGB}, BG: col, Bold: true}})
	}
	text := Rect{X: 1, Y: 2, W: w - 2, H: h - 4}
	if am.DX != 0 || am.DY != 0 {
		g = ShiftGrid(g, text, am.DX, am.DY)
	}
	if am.Note != "" {
		for i, r := range []rune(" " + am.Note) {
			if i < w {
				g.Set(i, 0, layout.Cell{R: r, A: layout.Attr{FG: layout.Color{Kind: layout.RGB}, BG: layout.Color{Kind: layout.RGB, R: 170, G: 200, B: 235}, Bold: true}})
			}
		}
	}
	if am.Scrolled > 0 {
		for i, r := range []rune(fmt.Sprintf(" SCROLLED BACK %d lines (wheel down, PgDn or End: live)", am.Scrolled)) {
			if i < w {
				g.Set(i, h-1, layout.Cell{R: r, A: layout.Attr{FG: layout.Color{Kind: layout.RGB}, BG: layout.Color{Kind: layout.RGB, R: 200, G: 200, B: 205}, Bold: true}})
			}
		}
	}
	return g, text
}

// HexColor parses "#rrggbb" (any colour ParseColor knows, made RGB); red when it cannot.
func HexColor(h string) layout.Color {
	if c, err := layout.ParseColor(h); err == nil {
		return layout.RGBOf(c)
	}
	return layout.Color{Kind: layout.RGB, R: 255, G: 60, B: 50}
}

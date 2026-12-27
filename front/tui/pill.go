// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import "github.com/waypointmu/waypointmu/display"

// Controls in a terminal that shows UTF-8 and 256 colours or more are filled pills; elsewhere
// they are words in brackets. The colours are those of the client's own tabs and title bars, and
// a terminal with 256 colours gets the nearest ones.

type pillTone int

const (
	pillIdle   pillTone = iota // at rest
	pillHover                  // the pointer is on it
	pillOn                     // chosen, pressed or with the keyboard
	pillDanger                 // an alert
	pillOff                    // cannot be used
)

var (
	pillInk  = display.RGB{R: 16, G: 14, B: 4}
	pillGold = display.RGB{R: 232, G: 196, B: 64}
)

func pillStyle(t pillTone) Style {
	st := Style{HasFG: true, HasBG: true, Attr: Bold | Pill}
	switch t {
	case pillHover:
		st.FG, st.BG = display.RGB{R: 255, G: 255, B: 255}, display.RGB{R: 88, G: 96, B: 128}
	case pillOn:
		st.FG, st.BG = pillInk, pillGold
	case pillDanger:
		st.FG, st.BG = display.RGB{R: 255, G: 255, B: 255}, display.RGB{R: 166, G: 48, B: 56}
	case pillOff:
		st.FG, st.BG, st.Attr = display.RGB{R: 120, G: 124, B: 140}, display.RGB{R: 38, G: 40, B: 52}, Pill
	default:
		st.FG, st.BG = display.RGB{R: 224, G: 228, B: 240}, display.RGB{R: 58, G: 62, B: 80}
	}
	return st
}

// pill draws s as a filled control at x, y in at most maxW cells, two cells of padding a side
// where there is room, and returns the cells it took.
func (c *composer) pill(x, y, maxW int, s string, t pillTone) int {
	pad := 2
	w := TextWidth(s) + 2*pad
	if w > maxW {
		pad = max((maxW-TextWidth(s))/2, 0)
		w = maxW
	}
	if w <= 0 {
		return 0
	}
	if t == pillIdle && c.pointed && y == c.py && x <= c.px && c.px < x+w {
		t = pillHover
	}
	st := pillStyle(t)
	for i := range w {
		c.b.Set(x+i, y, ' ', st)
	}
	c.b.Text(x+pad, y, w-pad, s, st)
	return w
}

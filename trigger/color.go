// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/line"
)

// Colour conditions: a trigger condition on the colours of the line's characters rather than on
// its text (Mudlet's colour triggers, TTrigger::match_color_pattern). Every language can use them:
// lang/js as the "color" style, native Lua as wpmu.trigger{color = ...}, the Mudlet layer for
// tempColorTrigger, tempAnsiColorTrigger and colour patterns of package triggers.

// ColorMode says what one side (foreground or background) of a colour condition accepts.
type ColorMode uint8

const (
	ColorIgnore  ColorMode = iota // any colour
	ColorDefault                  // the default colour (of that side)
	ColorExact                    // ColorSel.Color
)

// ColorSel is one side of a colour condition.
type ColorSel struct {
	Mode  ColorMode
	Color line.Color // ColorExact: a palette index or an RGB colour
}

// ColorCond is a colour condition: the characters whose foreground and background both satisfy
// it match. Ignoring both sides is not a condition (ErrColorIgnored).
type ColorCond struct {
	Fg, Bg ColorSel
}

// ErrColorIgnored is returned for a colour condition that ignores both sides.
var ErrColorIgnored = errors.New("trigger: a colour condition cannot ignore both the foreground and the background")

// Mudlet's colour numbers for the two special values (TTrigger::scmIgnored, scmDefault).
const (
	ANSIIgnored = -1
	ANSIDefault = -2
)

// ColorSelANSI reads Mudlet's colour number convention: -1 ignore, -2 the default colour, 0-255 a
// palette index.
func ColorSelANSI(n int) (ColorSel, error) {
	switch {
	case n == ANSIIgnored:
		return ColorSel{}, nil
	case n == ANSIDefault:
		return ColorSel{Mode: ColorDefault}, nil
	case n >= 0 && n <= 255:
		return ColorSel{Mode: ColorExact, Color: line.IndexColor(uint8(n))}, nil
	}
	return ColorSel{}, fmt.Errorf("trigger: colour number %d is not -1 (ignore), -2 (default) or 0 to 255", n)
}

// ANSI is the inverse of ColorSelANSI for ignore, default and palette indices; an RGB colour has
// no ANSI number and gives ok false.
func (s ColorSel) ANSI() (n int, ok bool) {
	switch s.Mode {
	case ColorIgnore:
		return ANSIIgnored, true
	case ColorDefault:
		return ANSIDefault, true
	}
	if s.Color.Kind == line.Indexed {
		return int(s.Color.Index), true
	}
	return 0, false
}

// Valid reports ErrColorIgnored when the condition ignores both sides.
func (c ColorCond) Valid() error {
	if c.Fg.Mode == ColorIgnore && c.Bg.Mode == ColorIgnore {
		return ErrColorIgnored
	}
	return nil
}

// String is the condition's text form, which ParseColorCond reads back: "fg:<sel>,bg:<sel>" where
// a sel is "ignore", "default", a palette index 0-255 or "#rrggbb".
func (c ColorCond) String() string { return "fg:" + c.Fg.String() + ",bg:" + c.Bg.String() }

func (s ColorSel) String() string {
	switch s.Mode {
	case ColorIgnore:
		return "ignore"
	case ColorDefault:
		return "default"
	}
	if s.Color.Kind == line.RGB {
		return fmt.Sprintf("#%06x", s.Color.RGB)
	}
	return strconv.Itoa(int(s.Color.Index))
}

// ParseColorSel reads one side: "ignore" (or "" or "-1"), "default" (or "-2"), a palette index
// 0-255, or "#rrggbb".
func ParseColorSel(s string) (ColorSel, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "ignore", "-1":
		return ColorSel{}, nil
	case "default", "-2":
		return ColorSel{Mode: ColorDefault}, nil
	}
	if strings.HasPrefix(s, "#") && len(s) == 7 {
		v, err := strconv.ParseUint(s[1:], 16, 32)
		if err != nil {
			return ColorSel{}, fmt.Errorf("trigger: bad colour %q", s)
		}
		return ColorSel{Mode: ColorExact, Color: line.RGBColor(uint32(v))}, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return ColorSel{}, fmt.Errorf("trigger: bad colour %q (ignore, default, 0-255 or #rrggbb)", s)
	}
	return ColorSelANSI(n)
}

// ParseColorCond reads the text form of ColorCond.String ("fg:2,bg:default"; a missing side is
// ignored).
func ParseColorCond(s string) (ColorCond, error) {
	var c ColorCond
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			return c, fmt.Errorf("trigger: bad colour condition %q (fg:<colour>,bg:<colour>)", s)
		}
		sel, err := ParseColorSel(v)
		if err != nil {
			return c, err
		}
		switch strings.TrimSpace(strings.ToLower(k)) {
		case "fg":
			c.Fg = sel
		case "bg":
			c.Bg = sel
		default:
			return c, fmt.Errorf("trigger: bad colour condition %q (fg:<colour>,bg:<colour>)", s)
		}
	}
	return c, c.Valid()
}

// CellColor is one character's colours.
type CellColor struct {
	Fg, Bg line.Color
}

// ColorCursor is a Cursor that also knows its characters' colours, one per character (rune) of
// Text(), as the line arrived. Matchers use it for colour conditions; a Cursor without it matches
// no colour condition.
type ColorCursor interface {
	Cursor
	Colors() []CellColor
}

// Palette gives the RGB a colour shows as (bg: the colour is a background, so Default means the
// default background). With a Palette colours compare by appearance, as Mudlet does (palette red
// and #800000 are the same colour when the palette says so); without one, by identity.
type Palette func(c line.Color, bg bool) uint32

func (s ColorSel) matches(c line.Color, bg bool, pal Palette) bool {
	switch s.Mode {
	case ColorIgnore:
		return true
	case ColorDefault:
		if pal != nil {
			return pal(c, bg) == pal(line.Color{}, bg)
		}
		return c.Kind == line.Default
	}
	if pal != nil {
		return pal(c, bg) == pal(s.Color, bg)
	}
	return c == s.Color
}

// Matches reports whether one character's colours satisfy the condition.
func (c ColorCond) Matches(cc CellColor, pal Palette) bool {
	if c.Valid() != nil {
		return false
	}
	return c.Fg.matches(cc.Fg, false, pal) && c.Bg.matches(cc.Bg, true, pal)
}

// Runs returns the [begin, end) character ranges of the longest runs of cells whose colours
// satisfy the condition, in order (TTrigger::match_color_pattern: every run is one capture).
func (c ColorCond) Runs(cells []CellColor, pal Palette) [][2]int {
	if c.Valid() != nil {
		return nil
	}
	var out [][2]int
	start := -1
	for i, cc := range cells {
		if c.Matches(cc, pal) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out = append(out, [2]int{start, i})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, [2]int{start, len(cells)})
	}
	return out
}

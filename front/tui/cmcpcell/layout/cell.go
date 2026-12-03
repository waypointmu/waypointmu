// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package layout is the cell primitives the CMCP cell renderer draws with: a port of the parts of
// wpmu's internal/layout it uses (grid, cells and colours, the half-block canvas, the radar dish),
// unchanged, so both clients draw the same cells.
package layout

import (
	"fmt"
	"strconv"
	"strings"
)

// ColorKind selects how a Color is interpreted.
type ColorKind uint8

const (
	Default ColorKind = iota
	ANSI              // N = 0..15
	Indexed           // N = 0..255
	RGB
)

// Color is a terminal color.
type Color struct {
	Kind    ColorKind
	N       uint8
	R, G, B uint8
}

// Attr is a text style.
type Attr struct {
	FG, BG                                Color
	Bold, Dim, Italic, Underline, Reverse bool
}

// Cell is one styled character.
type Cell struct {
	R rune
	A Attr
	L uint32 // the link this character belongs to (an MXP/Pueblo link id), 0 = none
}

// Grid is a w x h rectangle of cells (row-major).
type Grid struct {
	W, H  int
	Cells []Cell
}

// NewGrid makes a blank grid.
func NewGrid(w, h int) *Grid {
	g := &Grid{W: w, H: h, Cells: make([]Cell, w*h)}
	for i := range g.Cells {
		g.Cells[i].R = ' '
	}
	return g
}

// At returns the cell at x,y.
func (g *Grid) At(x, y int) Cell { return g.Cells[y*g.W+x] }

// Set stores a cell if in range.
func (g *Grid) Set(x, y int, c Cell) {
	if x >= 0 && y >= 0 && x < g.W && y < g.H {
		g.Cells[y*g.W+x] = c
	}
}

// Row returns row y as plain text (trailing blanks kept).
func (g *Grid) Row(y int) string {
	var b strings.Builder
	for x := 0; x < g.W; x++ {
		b.WriteRune(g.At(x, y).R)
	}
	return b.String()
}

// Text returns all rows joined by newlines.
func (g *Grid) Text() string {
	rows := make([]string, g.H)
	for y := range rows {
		rows[y] = strings.TrimRight(g.Row(y), " ")
	}
	return strings.Join(rows, "\n")
}

var colorNames = map[string]uint8{
	"black": 0, "red": 1, "green": 2, "yellow": 3, "blue": 4, "magenta": 5, "cyan": 6, "white": 7,
	"gray": 8, "grey": 8, "brred": 9, "brgreen": 10, "bryellow": 11, "brblue": 12, "brmagenta": 13, "brcyan": 14, "brwhite": 15,
	"orange": 208,
}

// ParseColor understands names (red, brgreen, gray), "#rrggbb", "rgb:r,g,b",
// "ansi:N", "256:N" and a bare number 0-255.
func ParseColor(s string) (Color, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case s == "" || s == "default":
		return Color{}, nil
	case strings.HasPrefix(s, "#") && len(s) == 7:
		v, err := strconv.ParseUint(s[1:], 16, 32)
		if err != nil {
			return Color{}, fmt.Errorf("bad color %q", s)
		}
		return Color{Kind: RGB, R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}, nil
	case strings.HasPrefix(s, "rgb:"):
		p := strings.Split(s[4:], ",")
		if len(p) == 3 {
			var c Color
			c.Kind = RGB
			for i, d := range []*uint8{&c.R, &c.G, &c.B} {
				n, err := strconv.Atoi(strings.TrimSpace(p[i]))
				if err != nil || n < 0 || n > 255 {
					return Color{}, fmt.Errorf("bad color %q", s)
				}
				*d = uint8(n)
			}
			return c, nil
		}
	case strings.HasPrefix(s, "ansi:"), strings.HasPrefix(s, "256:"):
		n, err := strconv.Atoi(s[strings.IndexByte(s, ':')+1:])
		if err == nil && n >= 0 && n < 256 {
			if strings.HasPrefix(s, "ansi:") && n < 16 {
				return Color{Kind: ANSI, N: uint8(n)}, nil
			}
			return Color{Kind: Indexed, N: uint8(n)}, nil
		}
	}
	if n, ok := colorNames[s]; ok {
		if n < 16 {
			return Color{Kind: ANSI, N: n}, nil
		}
		return Color{Kind: Indexed, N: n}, nil
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n < 256 {
		return Color{Kind: Indexed, N: uint8(n)}, nil
	}
	return Color{}, fmt.Errorf("unknown color %q", s)
}

// Rect is a rectangle of cells.
type Rect struct{ X, Y, W, H int }

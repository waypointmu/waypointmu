// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"strconv"
	"strings"
)

// sgr applies one SGR parameter list (the text between ESC[ and m). Colons are treated as
// semicolons so both 38;2;r;g;b and 38:2:r:g:b work.
func (d *Decoder) sgr(params string) {
	params = strings.ReplaceAll(params, ":", ";")
	if params == "" {
		params = "0"
	}
	ps := strings.Split(params, ";")
	num := func(i int) (int, bool) {
		if i >= len(ps) {
			return 0, false
		}
		n, err := strconv.Atoi(ps[i])
		return n, err == nil
	}
	for i := 0; i < len(ps); i++ {
		n, ok := num(i)
		if !ok {
			if ps[i] == "" {
				n = 0
			} else {
				continue
			}
		}
		switch {
		case n == 0:
			d.st.fg, d.st.bg, d.st.attr = Color{}, Color{}, 0
		case n == 1:
			d.st.attr |= Bold
		case n == 2:
			d.st.attr |= Dim
		case n == 3:
			d.st.attr |= Italic
		case n == 4:
			d.st.attr |= Underline
		case n == 5 || n == 6:
			d.st.attr |= Blink
		case n == 7:
			d.st.attr |= Reverse
		case n == 8:
			d.st.attr |= Hidden
		case n == 9:
			d.st.attr |= Strike
		case n == 21 || n == 22:
			d.st.attr &^= Bold | Dim
		case n == 23:
			d.st.attr &^= Italic
		case n == 24:
			d.st.attr &^= Underline
		case n == 25:
			d.st.attr &^= Blink
		case n == 27:
			d.st.attr &^= Reverse
		case n == 28:
			d.st.attr &^= Hidden
		case n == 29:
			d.st.attr &^= Strike
		case n >= 30 && n <= 37:
			d.st.fg = IndexColor(uint8(n - 30))
		case n == 39:
			d.st.fg = Color{}
		case n >= 40 && n <= 47:
			d.st.bg = IndexColor(uint8(n - 40))
		case n == 49:
			d.st.bg = Color{}
		case n == 53:
			d.st.attr |= Overline
		case n == 55:
			d.st.attr &^= Overline
		case n >= 90 && n <= 97:
			d.st.fg = IndexColor(uint8(n - 90 + 8))
		case n >= 100 && n <= 107:
			d.st.bg = IndexColor(uint8(n - 100 + 8))
		case n == 38 || n == 48:
			mode, _ := num(i + 1)
			var c Color
			switch mode {
			case 5:
				v, ok := num(i + 2)
				if !ok || v < 0 || v > 255 {
					return
				}
				c, i = IndexColor(uint8(v)), i+2
			case 2:
				r, ok1 := num(i + 2)
				g, ok2 := num(i + 3)
				b, ok3 := num(i + 4)
				if !ok1 || !ok2 || !ok3 {
					return
				}
				c, i = RGBColor(uint32(clamp(r))<<16|uint32(clamp(g))<<8|uint32(clamp(b))), i+4
			default:
				return
			}
			if n == 38 {
				d.st.fg = c
			} else {
				d.st.bg = c
			}
		}
	}
}

func clamp(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// namedColors are the HTML/X11 names games commonly use in MXP and Pueblo.
var namedColors = map[string]uint32{
	"black": 0x000000, "white": 0xFFFFFF, "red": 0xFF0000, "green": 0x008000, "lime": 0x00FF00,
	"blue": 0x0000FF, "yellow": 0xFFFF00, "cyan": 0x00FFFF, "aqua": 0x00FFFF, "magenta": 0xFF00FF,
	"fuchsia": 0xFF00FF, "silver": 0xC0C0C0, "gray": 0x808080, "grey": 0x808080, "maroon": 0x800000,
	"olive": 0x808000, "purple": 0x800080, "teal": 0x008080, "navy": 0x000080, "orange": 0xFFA500,
	"brown": 0xA52A2A, "pink": 0xFFC0CB, "gold": 0xFFD700, "violet": 0xEE82EE, "indigo": 0x4B0082,
	"darkred": 0x8B0000, "darkgreen": 0x006400, "darkblue": 0x00008B, "darkcyan": 0x008B8B,
	"darkmagenta": 0x8B008B, "darkgray": 0xA9A9A9, "darkgrey": 0xA9A9A9, "lightgray": 0xD3D3D3,
	"lightgrey": 0xD3D3D3, "lightblue": 0xADD8E6, "lightgreen": 0x90EE90, "lightyellow": 0xFFFFE0,
	"lightcyan": 0xE0FFFF, "orangered": 0xFF4500, "crimson": 0xDC143C, "khaki": 0xF0E68C,
	"salmon": 0xFA8072, "tan": 0xD2B48C, "turquoise": 0x40E0D0, "skyblue": 0x87CEEB,
	"steelblue": 0x4682B4, "slategray": 0x708090, "forestgreen": 0x228B22, "goldenrod": 0xDAA520,
}

// parseColor reads "#rrggbb", "#rgb" or a colour name.
func parseColor(s string) (Color, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return Color{}, false
	}
	if s[0] == '#' {
		h := s[1:]
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		if len(h) != 6 {
			return Color{}, false
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return Color{}, false
		}
		return RGBColor(uint32(v)), true
	}
	if v, ok := namedColors[s]; ok {
		return RGBColor(v), true
	}
	return Color{}, false
}

func applyColors(st *style, fg, bg string) {
	if c, ok := parseColor(fg); ok {
		st.fg = c
	}
	if c, ok := parseColor(bg); ok {
		st.bg = c
	}
}

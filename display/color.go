// SPDX-License-Identifier: GPL-3.0-or-later

package display

import (
	"math"
	"sync"
)

// RGB is a 24-bit colour. Scripts always give RGB; the renderer quantises (04, section 5).
type RGB struct{ R, G, B uint8 }

// Lab is a colour in OKLab.
type Lab struct{ L, A, B float64 }

func srgbToLinear(c uint8) float64 {
	v := float64(c) / 255
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

// OKLab converts c to OKLab (Björn Ottosson's matrices).
func (c RGB) OKLab() Lab {
	r, g, b := srgbToLinear(c.R), srgbToLinear(c.G), srgbToLinear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return Lab{
		L: 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		A: 1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		B: 0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

// Chroma is the OKLab chroma.
func (l Lab) Chroma() float64 { return math.Hypot(l.A, l.B) }

func dist2(a, b Lab) float64 {
	dl, da, db := a.L-b.L, a.A-b.A, a.B-b.B
	return dl*dl + da*da + db*db
}

// Standard16 is xterm's default 16 colours.
var Standard16 = [16]RGB{
	{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
	{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
}

var cubeLevels = [6]uint8{0, 95, 135, 175, 215, 255}

// Xterm256 returns the standard RGB value of xterm palette index i (0-15 are Standard16).
func Xterm256(i int) RGB {
	switch {
	case i < 16:
		return Standard16[i]
	case i < 232:
		i -= 16
		return RGB{cubeLevels[i/36], cubeLevels[(i/6)%6], cubeLevels[i%6]}
	default:
		v := uint8(8 + 10*(i-232))
		return RGB{v, v, v}
	}
}

var (
	labOnce  sync.Once
	lab256   [256]Lab
	lut256   []uint8 // 32768 entries: 5 bits per channel -> nearest index in 16..255
	chromaHi = 0.08  // a colour above this chroma never maps to black, white or grey at 16 colours
)

func initTables() {
	labOnce.Do(func() {
		for i := 0; i < 256; i++ {
			lab256[i] = Xterm256(i).OKLab()
		}
		lut256 = make([]uint8, 1<<15)
		for k := range lut256 {
			c := RGB{expand5(uint8(k >> 10)), expand5(uint8((k >> 5) & 31)), expand5(uint8(k & 31))}
			lut256[k] = uint8(nearestIn(c.OKLab(), 16, 256))
		}
	})
}

// expand5 widens a 5-bit channel to 8 bits by repeating its top bits (0 -> 0, 31 -> 255).
func expand5(v uint8) uint8 { return v<<3 | v>>2 }

func nearestIn(l Lab, from, to int) int {
	best, bd := from, math.Inf(1)
	for i := from; i < to; i++ {
		if d := dist2(l, lab256[i]); d < bd {
			best, bd = i, d
		}
	}
	return best
}

// Nearest256 is the exact OKLab nearest xterm index among 16-255 (the 0-15 colours are themed by the
// user and unknown unless the terminal answered OSC 4; see Quantizer).
func Nearest256(c RGB) int {
	initTables()
	return nearestIn(c.OKLab(), 16, 256)
}

// Quantizer maps RGB to palette indices for one display: the fast table for 256 colours, the
// chroma-preserving search for 16, the user's real 0-15 when known, and the contrast guard.
// A Quantizer is not safe for concurrent use; each renderer owns one. The shared tables are
// read-only after their first build.
type Quantizer struct {
	p16   [16]Lab
	real  bool // p16 holds the terminal's own 0-15 (OSC 4)
	cache map[RGB]uint8
}

// NewQuantizer returns a Quantizer. palette16 is the terminal's 0-15 when it answered OSC 4, else nil.
func NewQuantizer(palette16 *[16]RGB) *Quantizer {
	initTables()
	q := &Quantizer{cache: make(map[RGB]uint8, 256)}
	src := Standard16
	if palette16 != nil {
		src, q.real = *palette16, true
	}
	for i, c := range src {
		q.p16[i] = c.OKLab()
	}
	return q
}

// cacheMax bounds a Quantizer's cache; it is cleared when full.
const cacheMax = 4096

// To256 maps c to a 256-colour index: the exact OKLab nearest (over 16-255, plus the terminal's own
// 0-15 when known), cached per Quantizer because a renderer reuses few colours.
func (q *Quantizer) To256(c RGB) uint8 {
	if i, ok := q.cache[c]; ok {
		return i
	}
	l := c.OKLab()
	best := nearestIn(l, 16, 256)
	if q.real {
		bd := dist2(l, lab256[best])
		for i := 0; i < 16; i++ {
			if d := dist2(l, q.p16[i]); d < bd {
				best, bd = i, d
			}
		}
	}
	if len(q.cache) >= cacheMax {
		clear(q.cache)
	}
	q.cache[c] = uint8(best)
	return uint8(best)
}

// Fast256 is one read of the 32,768-entry table (5 bits per channel; standard palette only). It is
// within about 0.05 OKLab of the exact answer: right for bulk work such as dithering images, while
// text and UI colours use To256.
func Fast256(c RGB) uint8 {
	initTables()
	return lut256[int(c.R>>3)<<10|int(c.G>>3)<<5|int(c.B>>3)]
}

// neutral16 are the indices that are black, white or grey.
var neutral16 = [16]bool{0: true, 7: true, 8: true, 15: true}

// To16 maps c to one of the 16 colours; a colour with chroma above 0.08 never maps to black, white
// or grey, so a dim saturated colour keeps its hue.
func (q *Quantizer) To16(c RGB) uint8 {
	l := c.OKLab()
	keepHue := l.Chroma() > chromaHi
	best, bd := 0, math.Inf(1)
	for i := 0; i < 16; i++ {
		if keepHue && neutral16[i] {
			continue
		}
		if d := dist2(l, q.p16[i]); d < bd {
			best, bd = i, d
		}
	}
	return uint8(best)
}

// Index maps c at the given depth (Depth16 or Depth256).
func (q *Quantizer) Index(c RGB, depth int) uint8 {
	if depth <= Depth16 {
		return q.To16(c)
	}
	return q.To256(c)
}

func (q *Quantizer) labOf(i uint8, depth int) Lab {
	if int(i) < 16 {
		return q.p16[i]
	}
	return lab256[i]
}

// Pair quantises a foreground and background together with the contrast guard: if both land on the
// same index, or their OKLab lightness differs by less than 0.25, the foreground becomes whichever
// of text (the theme's color.text) and its inverse contrasts more with the background.
func (q *Quantizer) Pair(fg, bg, text RGB, depth int) (fi, bi uint8) {
	fi, bi = q.Index(fg, depth), q.Index(bg, depth)
	fl, bl := q.labOf(fi, depth), q.labOf(bi, depth)
	if fi != bi && math.Abs(fl.L-bl.L) >= 0.25 {
		return fi, bi
	}
	inv := RGB{255 - text.R, 255 - text.G, 255 - text.B}
	a, b := q.Index(text, depth), q.Index(inv, depth)
	if math.Abs(q.labOf(a, depth).L-bl.L) >= math.Abs(q.labOf(b, depth).L-bl.L) {
		return a, bi
	}
	return b, bi
}

// IsDark reports whether a background colour reads as dark (OKLab L below 0.5).
func IsDark(bg RGB) bool { return bg.OKLab().L < 0.5 }

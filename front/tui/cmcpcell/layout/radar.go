// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package layout

import "math"

func scaleRGB(r, g, b uint8, f float64) Color {
	f = math.Max(0, math.Min(1, f))
	return Color{Kind: RGB, R: uint8(float64(r) * f), G: uint8(float64(g) * f), B: uint8(float64(b) * f)}
}

func lerpColor(a, b Color, t float64) Color {
	mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return Color{Kind: RGB, R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B)}
}

// braille dot bits for a dot at (x 0..1, y 0..3) in a cell.
var brailleBit = [2][4]uint8{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}

type dotCanvas struct {
	w, h int // cells
	bits []uint8
	col  []Color
	prio []int8
}

func newDotCanvas(w, h int) *dotCanvas {
	n := w * h
	return &dotCanvas{w: w, h: h, bits: make([]uint8, n), col: make([]Color, n), prio: make([]int8, n)}
}

// set lights the dot (px,py) and colours its cell if prio is at least the cell's.
func (d *dotCanvas) set(px, py int, c Color, prio int8) {
	cx, cy := px>>1, py>>2
	if px < 0 || py < 0 || cx >= d.w || cy >= d.h {
		return
	}
	i := cy*d.w + cx
	d.bits[i] |= brailleBit[px&1][py&3]
	if prio >= d.prio[i] {
		d.prio[i] = prio
		d.col[i] = c
	}
}

func contactRGB(kind string) (uint8, uint8, uint8) {
	switch kind {
	case "H":
		return 255, 64, 64
	case "F":
		return 77, 166, 255
	case "N":
		return 255, 210, 77
	}
	return 235, 235, 235
}

func normDeg(a float64) float64 {
	a = math.Mod(a, 360)
	if a < 0 {
		a += 360
	}
	return a
}

// RadarContact is one blip of the radar dish: bearing in degrees (0 = up), range 0..100 (percent
// of the dish radius), Kind F friend, H hostile, N neutral, U unknown.
type RadarContact struct {
	ID      string
	Bearing float64
	Range   float64
	Kind    string
	Mark    rune // the blip character (default a dot)
	Bold    bool // draw it emphasised (the selected contact)
}

// RadarPalette colours the dish; the zero value is the classic green of /lcars.
type RadarPalette struct {
	Sweep, Head, Ring, Outer, Grid, Centre Color
	Set                                    bool
}

// RadarOpts describes a radar dish picture.
type RadarOpts struct {
	W, H     int     // cells
	Trail    float64 // degrees of fading sweep trail (default 100)
	Rings    int     // range rings (default 3)
	Sweep    float64 // sweep head, degrees, 0 = up
	Contacts []RadarContact
	BG       Color
	Palette  RadarPalette
}

// RenderRadar draws the /lcars sensor dish: Braille dots (2 x 4 per cell) in truecolor, a sweep with
// a fading trail, range rings, a cross hair and contacts that glow brightest just after the sweep
// passes. It is the one dish drawing in gtf: the {radar} template widget and the CMCP screens both
// call it.
func RenderRadar(o RadarOpts) *CellBlock {
	w, h := o.W, o.H
	if o.Trail <= 0 {
		o.Trail = 100
	}
	if o.Rings <= 0 {
		o.Rings = 3
	}
	pal := o.Palette
	if !pal.Set {
		pal = RadarPalette{Sweep: Color{Kind: RGB, R: 20, G: 255, B: 110}, Head: Color{Kind: RGB, R: 190, G: 255, B: 210},
			Ring: Color{Kind: RGB, G: 90, B: 55}, Outer: Color{Kind: RGB, G: 190, B: 90}, Grid: Color{Kind: RGB, G: 70, B: 45},
			Centre: Color{Kind: RGB, R: 120, G: 255, B: 170}, Set: true}
	}
	trail, rings, sweep := o.Trail, o.Rings, o.Sweep
	d := newDotCanvas(w, h)
	pw, ph := float64(w*2), float64(h*4)
	cx, cy := (pw-1)/2, (ph-1)/2
	R := math.Min(cx, cy)
	sw := pal.Sweep
	for py := 0; py < h*4; py++ {
		for px := 0; px < w*2; px++ {
			dx, dy := float64(px)-cx, float64(py)-cy
			dist := math.Hypot(dx, dy)
			if dist > R+0.5 {
				continue
			}
			theta := normDeg(math.Atan2(dx, -dy) * 180 / math.Pi)
			delta := normDeg(sweep - theta)
			if delta < trail {
				in := math.Pow(1-delta/trail, 1.6)
				if in > 0.5 || (px+py)%2 == 0 {
					if delta < 2 {
						d.set(px, py, pal.Head, 3)
					} else if in > 0.05 {
						d.set(px, py, scaleRGB(sw.R, sw.G, sw.B, 0.15+0.85*in), 1)
					}
				}
			}
			for k := 1; k <= rings; k++ {
				rr := R * float64(k) / float64(rings)
				if math.Abs(dist-rr) < 0.55 {
					if k == rings {
						d.set(px, py, pal.Outer, 2)
					} else if (px+py)%2 == 0 {
						d.set(px, py, pal.Ring, 2)
					}
				}
			}
			if (math.Abs(dx) < 0.6 || math.Abs(dy) < 0.6) && (px+py)%3 == 0 {
				d.set(px, py, pal.Grid, 2)
			}
			if dist < 1.2 {
				d.set(px, py, pal.Centre, 4)
			}
		}
	}
	over := map[int]Cell{}
	for _, ct := range o.Contacts {
		a := ct.Bearing * math.Pi / 180
		rr := math.Max(0, math.Min(100, ct.Range)) / 100 * R * 0.94
		x, y := cx+rr*math.Sin(a), cy-rr*math.Cos(a)
		cxc, cyc := int(x)>>1, int(y)>>2
		if cxc < 0 || cyc < 0 || cxc >= w || cyc >= h {
			continue
		}
		ping := 1 - normDeg(sweep-normDeg(ct.Bearing))/360 // brightest just after the sweep passes
		rC, gC, bC := contactRGB(ct.Kind)
		col := scaleRGB(rC, gC, bC, 0.35+0.65*ping)
		mark := ct.Mark
		if mark == 0 {
			mark = '●'
		}
		over[cyc*w+cxc] = Cell{R: mark, A: Attr{FG: col, Bold: ct.Bold || ping > 0.85, Reverse: ct.Bold}}
		if cxc+1 < w {
			if _, taken := over[cyc*w+cxc+1]; !taken && ct.ID != "" {
				lc := []rune(ct.ID)[0]
				over[cyc*w+cxc+1] = Cell{R: lc, A: Attr{FG: scaleRGB(rC, gC, bC, 0.55+0.45*ping)}}
			}
		}
	}
	blk := &CellBlock{W: w, H: h, Cells: make([]Cell, w*h)}
	for y := range h {
		for x := range w {
			i := y*w + x
			if oc, ok := over[i]; ok {
				oc.A.BG = o.BG
				blk.Cells[i] = oc
				continue
			}
			r := ' '
			if d.bits[i] != 0 {
				r = rune(0x2800) + rune(d.bits[i])
			}
			blk.Cells[i] = Cell{R: r, A: Attr{FG: d.col[i], BG: o.BG}}
		}
	}
	return blk
}

// Lerp blends two colours (both made RGB) by t in 0..1: the ramp of the gradient bars.
func Lerp(a, b Color, t float64) Color { return lerpColor(RGBOf(a), RGBOf(b), clamp01(t)) }

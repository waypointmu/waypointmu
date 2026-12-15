// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// The ground of the tiles view: the world tileset's terrain (the art kit's world/terrain, the same
// pictures the graphical clients draw), brought down to the few pixels a room has in half blocks.

import (
	"bytes"
	"embed"
	"image"
	"image/png"
	"sync"

	"github.com/waypointmu/waypointmu/display"
)

//go:embed mapterrain/*.png mapterrain/tokens/*.png
var mapTerrainFiles embed.FS

// mapTerrain is the picture of a material and how it is tinted (per channel, 1 is as drawn).
var mapTerrain = map[string]struct {
	file    string
	r, g, b float64
}{
	"street": {"cobble", 1, 1, 1}, "ruins": {"cobble", 1.05, .98, .88}, "floor": {"flag", 1, 1, 1}, "wood": {"plank", 1, 1, 1},
	"dirt": {"dirt", 1, 1, 1}, "swamp": {"dirt", .8, 1, .7}, "grass": {"grass", 1, 1, 1}, "hills": {"grass", 1.2, 1.1, .8},
	"forest": {"grass", .6, .75, .6}, "water": {"water", 1, 1, 1}, "deep": {"water", .6, .65, .8}, "sky": {"water", 1.5, 1.4, 1.2},
	"sand": {"sand", 1, 1, 1}, "snow": {"sand", 1.15, 1.25, 1.55}, "rock": {"rock", 1, 1, 1}, "lava": {"rock", 2, .75, .4},
	"cave": {"cave", 1, 1, 1}, "sewer": {"cave", .9, 1.15, .9}, "catacomb": {"cave", 1.1, .95, 1.2},
}

var mapTerrainOnce = sync.OnceValue(func() map[string]image.Image {
	out := map[string]image.Image{}
	ents, _ := mapTerrainFiles.ReadDir("mapterrain")
	for _, e := range ents {
		b, err := mapTerrainFiles.ReadFile("mapterrain/" + e.Name())
		if err != nil {
			continue
		}
		if img, err := png.Decode(bytes.NewReader(b)); err == nil {
			out[e.Name()[:len(e.Name())-len(".png")]] = img
		}
	}
	return out
})

// terrainPixel is pixel i, j of a w x h drawing of material's ground; which picks one of the
// four quarters of the sheet, so neighbouring rooms do not repeat.
func terrainPixel(material string, which, i, j, w, h int) (display.RGB, bool) {
	t, ok := mapTerrain[material]
	if !ok {
		return display.RGB{}, false
	}
	img := mapTerrainOnce()[t.file]
	if img == nil {
		return display.RGB{}, false
	}
	b := img.Bounds()
	qw, qh := b.Dx()/2, b.Dy()/2
	ox, oy := b.Min.X+(which&1)*qw, b.Min.Y+(which>>1&1)*qh
	var r, g, bl, n float64
	for y := j * qh / h; y < max((j+1)*qh/h, j*qh/h+1); y++ {
		for x := i * qw / w; x < max((i+1)*qw/w, i*qw/w+1); x++ {
			cr, cg, cb, _ := img.At(ox+x, oy+y).RGBA()
			r, g, bl, n = r+float64(cr>>8), g+float64(cg>>8), bl+float64(cb>>8), n+1
		}
	}
	k := func(v, f float64) uint8 { return uint8(min(255, v/n*f)) }
	return display.RGB{R: k(r, t.r), G: k(g, t.g), B: k(bl, t.b)}, true
}

// The figures of the markers, by kind.
var mapTokens = map[string]string{"you": "ranger", "party": "mage", "npc": "shopkeeper", "shop": "shopkeeper", "guard": "guard", "hostile": "tide-crab"}

var mapTokensOnce = sync.OnceValue(func() map[string]image.Image {
	out := map[string]image.Image{}
	for _, name := range mapTokens {
		if b, err := mapTerrainFiles.ReadFile("mapterrain/tokens/" + name + ".png"); err == nil {
			if img, err := png.Decode(bytes.NewReader(b)); err == nil {
				out[name] = img
			}
		}
	}
	return out
})

// mapPixels is one room's drawing, two pixels to a character cell.
type mapPixels struct {
	w, h int
	p    []display.RGB
}

func (m *mapPixels) set(x, y int, c display.RGB) {
	if x >= 0 && y >= 0 && x < m.w && y < m.h {
		m.p[y*m.w+x] = c
	}
}

func scaleRGB(c display.RGB, f float64) display.RGB {
	k := func(v uint8) uint8 { return uint8(max(0, min(255, float64(v)*f))) }
	return display.RGB{R: k(c.R), G: k(c.G), B: k(c.B)}
}

// token draws the figure of kind with its feet on row foot, centred on cx, th pixels tall.
func (m *mapPixels) token(kind string, cx, foot, th int) {
	img := mapTokensOnce()[mapTokens[kind]]
	if img == nil || th < 3 {
		return
	}
	b := img.Bounds()
	tw := max(2, th*b.Dx()/b.Dy())
	for j := range th {
		for i := range tw {
			var r, g, bl, a float64
			n := 0.0
			for y := j * b.Dy() / th; y < max((j+1)*b.Dy()/th, j*b.Dy()/th+1); y++ {
				for x := i * b.Dx() / tw; x < max((i+1)*b.Dx()/tw, i*b.Dx()/tw+1); x++ {
					cr, cg, cb, ca := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
					r, g, bl, a, n = r+float64(cr>>8), g+float64(cg>>8), bl+float64(cb>>8), a+float64(ca>>8), n+1
				}
			}
			if a/n < 90 {
				continue
			}
			// the colours come premultiplied: divide the coverage out again
			k := 255 / a
			m.set(cx-tw/2+i, foot-th+1+j, display.RGB{R: uint8(min(255, r*k)), G: uint8(min(255, g*k)), B: uint8(min(255, bl*k))})
		}
	}
}

var mapRoofs = []display.RGB{{R: 0x2c, G: 0x8a, B: 0x86}, {R: 0xc2, G: 0x4f, B: 0x30}, {R: 0x7d, G: 0x58, B: 0xa0}, {R: 0xc9, G: 0x9a, B: 0x35}}

// roof covers an indoor room the way the world view does: tiled roof above, a front with lit
// windows below.
func (m *mapPixels) roof(which int) {
	c := mapRoofs[((which%len(mapRoofs))+len(mapRoofs))%len(mapRoofs)]
	eave := m.h * 3 / 5
	for y := range m.h {
		for x := range m.w {
			var px display.RGB
			switch {
			case y == 0:
				px = scaleRGB(c, 1.35)
			case y < eave:
				f := 1 - 0.5*float64(y)/float64(eave)
				if (x+2*(y/2))%4 == 0 || y%2 == 0 && m.h >= 12 {
					f *= 0.78
				}
				px = scaleRGB(c, f)
			case y == eave:
				px = scaleRGB(c, 0.3)
			default:
				px = display.RGB{R: 0x8a, G: 0x5c, B: 0x38}
				if x == 0 || x == m.w-1 || y == m.h-1 {
					px = display.RGB{R: 0x4c, G: 0x32, B: 0x22}
				}
				wy := (y - eave - 1) * 4 / max(1, m.h-eave-1)
				wx := x * 8 / m.w
				if (wy == 1 || wy == 2) && (wx == 2 || wx == 5) {
					px = display.RGB{R: 0xff, G: 0xc8, B: 0x4a}
				}
			}
			m.set(x, y, px)
		}
	}
}

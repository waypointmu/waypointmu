// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"math"
)

// What a vector bake needs from a drawing: for each pixel the face that is on top and the band of light it was shaded
// in, from which a tool traces the region of each zone and colour slot (the Studio's model_bake_svg). Nothing here
// draws anything new: the same depth-buffer pass, read back.

// ZLayers is one drawing split into what is on top at each pixel.
type ZLayers struct {
	W, H  int
	Face  []int32      // per pixel: the face on top, -1 where nothing is drawn
	Band  []uint8      // per pixel: the band of light 0 (darkest) to 16
	Image *image.NRGBA // the engine's picture of the same view without outlines (lights are drawn in it)
	Glows []ZGlowAt    // the model's lights as the view sees them
}

// ZGlowAt is one light seen from a view: where it is in the picture, its size in pixels and whether a surface hides it.
type ZGlowAt struct {
	X, Y, R float32
	Zone    int32
	RGB     [3]float32
	Visible bool
}

// Layers draws the model once (no supersampling, no edge softening, no outlines, so every pixel has one face) and reads back the
// face and band of each pixel. The renderer's buffers are reused by the next drawing, so the slices are copies.
func (r *ZRenderer) Layers(o ZOptions) *ZLayers {
	o.Super, o.AA, o.Outline, o.Creases = false, false, OutlineOff, false
	img := r.Render(o)
	W, H := r.w, r.h
	l := &ZLayers{W: W, H: H, Face: make([]int32, W*H), Band: make([]uint8, W*H), Image: img}
	copy(l.Face, r.fid)
	for i, f := range l.Face {
		if f < 0 {
			continue
		}
		tab := &r.tabs[r.ftab[f]]
		c := r.col[i]
		best, bd := 8, int64(1<<62)
		for b := range tab {
			if tab[b] == c {
				best, bd = b, 0
				break
			}
			dr := int64(tab[b]&0xff) - int64(c&0xff)
			dg := int64(tab[b]>>8&0xff) - int64(c>>8&0xff)
			db := int64(tab[b]>>16&0xff) - int64(c>>16&0xff)
			if d := dr*dr + dg*dg + db*db; d < bd {
				best, bd = b, d
			}
		}
		l.Band[i] = uint8(best)
	}
	// the lights: project them as the drawing did
	m := r.m
	pal := m.palette(o.Palette)
	for gi := range m.glows {
		g := &m.glows[gi]
		sx, sy, sz := r.project(g.at, o)
		x, y := int(sx), int(sy)
		vis := false
		if x >= 0 && y >= 0 && x < W && y < H {
			vis = sz >= r.zb[y*W+x]-0.02*m.Radius
		}
		c := g.rgb
		if g.col != "" {
			c = zGlowColour(g.col, pal)
		}
		l.Glows = append(l.Glows, ZGlowAt{X: sx, Y: sy, R: g.r * r.scale(o), Zone: g.zone, RGB: [3]float32(c), Visible: vis})
	}
	return l
}

// FaceZoneSlot says, for each face, its zone (an index into Zones) and its colour slot (an index into SlotNames).
func (m *ZModel) FaceZoneSlot() (zone, slot []int32) {
	zone, slot = make([]int32, len(m.face)), make([]int32, len(m.face))
	for i, f := range m.face {
		zone[i], slot[i] = m.partZone[f.part], f.slot
	}
	return
}

// SlotNames are the model's colour slots, in the order a face's slot indexes them.
func (m *ZModel) SlotNames() []string { return append([]string(nil), m.slotName...) }

// project puts a point of the model where a drawing with these options puts it: pixel x and y, and the depth (bigger is
// nearer), as in Render.
func (r *ZRenderer) project(p [3]float32, o ZOptions) (sx, sy, sz float32) {
	a, e := o.Az*math.Pi/180, o.El*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	right := [3]float32{float32(sa), float32(-ca), 0}
	up := [3]float32{float32(-se * ca), float32(-se * sa), float32(ce)}
	dir := [3]float32{float32(ce * ca), float32(ce * sa), float32(se)}
	s := r.scale(o)
	cx, cy := float32(r.w)/2, float32(r.h)/2
	x, y, z := p[0], p[1], p[2]
	return cx + s*(right[0]*x+right[1]*y+right[2]*z), cy - s*(up[0]*x+up[1]*y+up[2]*z), dir[0]*x + dir[1]*y + dir[2]*z
}

// scale is pixels per model unit in a drawing with these options.
func (r *ZRenderer) scale(o ZOptions) float32 {
	zoom := o.Zoom
	if zoom <= 0 {
		zoom = 1
	}
	return float32(zoom*0.46*minF(float64(r.w), float64(r.h)*4/3)) / r.m.Radius
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

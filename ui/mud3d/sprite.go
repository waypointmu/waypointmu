// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// The sprite (gmcpkg/mud3d FORMAT.md, "The sprite"): a small bitmap of slot numbers drawn facing the viewer, at the
// model's centre, its width Size model units. Pixels are drawn square (no smoothing) and each takes the slot's
// middle colour; a view that names a frame's zone shows that frame.

import (
	"image"
	"math"
	"slices"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

type spriteData struct {
	w, h, frames int
	size         float64
	cells        []uint8
	zones        []string // frames 1 and on
}

func newSprite(s *m3.Sprite) *spriteData {
	if s == nil {
		return nil
	}
	return &spriteData{w: s.W, h: s.H, frames: s.Frames, size: s.Size, cells: s.Cells, zones: s.Zones}
}

func paintSprite(m *Model, g *geometry, v View, ramps []ramp, base *image.NRGBA) *image.NRGBA {
	if base == nil {
		base = image.NewNRGBA(image.Rect(0, 0, g.w, g.h))
	}
	d := m.sprite
	frame := 0
	for i, z := range d.zones {
		if slices.Contains(v.Damage, z) {
			frame = i + 1
			break
		}
	}
	cells := d.cells[frame*d.w*d.h : (frame+1)*d.w*d.h]
	px := d.size * float64(g.s) / float64(d.w) // device pixels of one sprite pixel
	cx, cy := float64(g.w)/2, float64(g.h)/2
	left, top := cx-px*float64(d.w)/2, cy-px*float64(d.h)/2
	for y := max(0, int(top)); y < min(g.h, int(top+px*float64(d.h))+1); y++ {
		for x := max(0, int(left)); x < min(g.w, int(left+px*float64(d.w))+1); x++ {
			// a device pixel takes the sprite pixels it covers, weighted: nearest when the sprite is bigger than the picture
			var sr, sg, sb, sa float64
			n := 0
			for j := range 2 {
				for i := range 2 {
					sx := int(math.Floor((float64(x) + (float64(i)+0.5)/2 - left) / px))
					sy := int(math.Floor((float64(y) + (float64(j)+0.5)/2 - top) / px))
					n++
					if sx < 0 || sy < 0 || sx >= d.w || sy >= d.h {
						continue
					}
					if c := cells[sy*d.w+sx]; c != m3.SpriteClear {
						col := ramps[c].c[1]
						sr, sg, sb, sa = sr+float64(col[0]), sg+float64(col[1]), sb+float64(col[2]), sa+1
					}
				}
			}
			if sa > 0 {
				over(base.Pix[y*base.Stride+4*x:][:4], rgb{float32(sr / sa), float32(sg / sa), float32(sb / sa)}, float32(sa/float64(n)))
			}
		}
	}
	return base
}

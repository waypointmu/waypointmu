// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// The field (gmcpkg/mud3d FORMAT.md, "The field"): many small rocks placed from a seed in a belt, a ball or a box. Each
// is drawn as a lumpy shaded blob, far to near, so a belt of a few hundred is a few hundred bytes of model.

import (
	"image"
	"math"
	"slices"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

type fieldData struct {
	shape     string
	count     int
	seed      uint32
	r         float64
	inner     float64
	thickness float64
	size      [2]float64
	lumpy     float64
	slots     []uint16
}

func newField(f *m3.Field) *fieldData {
	if f == nil {
		return nil
	}
	return &fieldData{shape: f.Shape, count: f.Count, seed: f.Seed, r: f.Radius, inner: f.Inner, thickness: f.Thickness, size: f.Size, lumpy: f.Lumpy, slots: f.Slots}
}

// hashf is a deterministic number in 0..1 from a seed, an instance and a channel.
func hashf(seed uint32, i, ch int) float64 {
	return hash2(int(seed)*7919+i*131+ch*17, i*29+ch*977+int(seed))
}

type rock struct {
	p        vec
	size     float64
	slot     uint16
	squash   float64
	rot, lum float64
}

// rocks are the instances, from the seed: the same field is the same everywhere.
func (d *fieldData) rocks() []rock {
	out := make([]rock, d.count)
	for i := range out {
		var p vec
		switch d.shape {
		case "ring":
			a := hashf(d.seed, i, 0) * 2 * math.Pi
			rr := d.r * math.Sqrt(d.inner*d.inner+(1-d.inner*d.inner)*hashf(d.seed, i, 1))
			h := (hashf(d.seed, i, 2) + hashf(d.seed, i, 3) - 1) * d.thickness * d.r
			p = vec{rr * math.Cos(a), rr * math.Sin(a), h}
		case "sphere":
			for k := 0; ; k++ { // rejection: a point in the ball
				p = vec{hashf(d.seed, i, 10+3*k)*2 - 1, hashf(d.seed, i, 11+3*k)*2 - 1, hashf(d.seed, i, 12+3*k)*2 - 1}
				if dot(p, p) <= 1 || k > 8 {
					break
				}
			}
			p = vec{p[0] * d.r, p[1] * d.r, p[2] * d.r}
		default: // box
			p = vec{(hashf(d.seed, i, 0)*2 - 1) * d.r, (hashf(d.seed, i, 1)*2 - 1) * d.r, (hashf(d.seed, i, 2)*2 - 1) * d.r * d.thickness}
		}
		sz := d.size[0] + (d.size[1]-d.size[0])*math.Pow(hashf(d.seed, i, 4), 2.2)
		out[i] = rock{p: p, size: sz, slot: d.slots[int(hashf(d.seed, i, 5)*float64(len(d.slots)))%len(d.slots)],
			squash: 0.62 + 0.38*hashf(d.seed, i, 6), rot: hashf(d.seed, i, 7) * math.Pi, lum: hashf(d.seed, i, 8) * 50}
	}
	return out
}

// paintField draws the rocks over base.
func paintField(m *Model, g *geometry, v View, ramps []ramp, base *image.NRGBA) *image.NRGBA {
	if base == nil {
		base = image.NewNRGBA(image.Rect(0, 0, g.w, g.h))
	}
	d := m.field
	a, e := float64(v.Az)*math.Pi/180, float64(v.El)*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	right, up, dir := vec{sa, -ca, 0}, vec{-se * ca, -se * sa, ce}, vec{ce * ca, ce * sa, se}
	// the light is the viewer's, from the upper left, as for ships: in screen coordinates
	light := norm(vec{-0.42, 0.6, 0.68})
	rs := d.rocks()
	type placed struct {
		x, y, depth, rad float64
		r                *rock
	}
	ps := make([]placed, len(rs))
	cx, cy, s := float64(g.w)/2, float64(g.h)/2, float64(g.s)
	for i := range rs {
		p := rs[i].p
		ps[i] = placed{x: cx + s*dot(p, right), y: cy - s*dot(p, up), depth: dot(p, dir), rad: rs[i].size * s, r: &rs[i]}
	}
	slices.SortFunc(ps, func(x, y placed) int {
		switch {
		case x.depth < y.depth:
			return -1
		case x.depth > y.depth:
			return 1
		}
		return 0
	})
	for _, p := range ps {
		rad := p.rad
		if rad < 0.45 {
			continue
		}
		ramp := &ramps[p.r.slot]
		x0, x1 := max(0, int(p.x-rad*1.5-1)), min(g.w, int(p.x+rad*1.5)+2)
		y0, y1 := max(0, int(p.y-rad*1.5-1)), min(g.h, int(p.y+rad*1.5)+2)
		cr, sr := math.Cos(p.r.rot), math.Sin(p.r.rot)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				dx, dy := float64(x)+0.5-p.x, float64(y)+0.5-p.y
				// into the rock's own frame: turned, one axis squashed
				u := (dx*cr + dy*sr) / rad
				w := (-dx*sr + dy*cr) / (rad * p.r.squash)
				ang := math.Atan2(w, u)
				lump := 1 + d.lumpy*0.35*(vnoise(math.Cos(ang)*1.7+p.r.lum, math.Sin(ang)*1.7+p.r.lum*0.37)-0.5)*2
				rr := math.Hypot(u, w) / lump
				cover := math.Min(1, (1-rr)*rad*math.Min(1, p.r.squash)+0.5)
				if rr >= 1 && cover <= 0 {
					continue
				}
				if cover <= 0 {
					continue
				}
				z := math.Sqrt(math.Max(0, 1-rr*rr))
				// the normal in screen space, the rock's own turn undone
				nx, ny := u*cr-w*sr, -(u*sr + w*cr)
				diff := nx*light[0] + ny*light[1] + z*light[2]
				t := float32(math.Max(0, math.Min(1, 0.18+0.82*(diff+0.1))))
				bump := (vnoise(u*2.4+p.r.lum, w*2.4) - 0.5) * 0.35
				t = float32(math.Max(0, math.Min(1, float64(t)+bump)))
				c := rampAt(&ramp.c, t)
				over(base.Pix[y*base.Stride+4*x:][:4], c, float32(math.Min(1, cover)))
			}
		}
	}
	return base
}

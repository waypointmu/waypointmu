// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"

	"github.com/waypointmu/gmcpkg/mud3de"
)

// Craters and tectonic cracks for the bare worlds. Both are built from layers at several scales, so that the world has a few
// large features, many middling ones and a great many small ones (craters are in about the proportion of rock falling on a
// moon: the number grows as the radius shrinks), and no feature is a polygon: a crater is a circle round a point of a jittered
// grid that is not cut off at the edge of its grid cell, and a crack is the edge of a cell of a field that has been warped by
// fractal noise.

// craterScales is how many sizes of crater there are, from the large basins to the small pits.
const craterScales = 4

// craters is the height a point gains or loses from the craters of the world: a flat floor in a bowl, a raised rim, and a
// short skirt of ejecta. The recipe's density is how likely a place on the grid is to hold a crater, its size the largest
// radius, its depth the height of the largest, its frequency the grid of the largest, its ejecta the skirt.
func (v *BodyView) craters(p vec3f) float32 {
	t := v.T
	dens, size, depth := clamp01(t[mud3de.RowCrater][0]), t[mud3de.RowCrater][1], t[mud3de.RowCrater][2]
	f, ejecta := t[mud3de.RowCrater2][0], t[mud3de.RowCrater2][1]
	var h float32
	amp := depth * 0.26
	fk := f * 0.4
	for k := 0; k < craterScales; k++ {
		h += amp * v.craterScale(p, fk, k, dens, size, ejecta)
		amp *= 0.58
		fk *= 2.15
	}
	return h
}

// craterScale is the craters of one size, in units of the rim's height (a bowl is about -1, a rim about +0.55).
func (v *BodyView) craterScale(p vec3f, fk float32, k int, dens, size, ejecta float32) float32 {
	q := p.scale(fk).add(seedOff(v.seed, 9+3*float32(k)))
	// the outline of every crater at this size wanders a little with the place
	wob := 0.5 + 0.5*gnoise(q[0]*2.7+4.1, q[1]*2.7-1.3, q[2]*2.7+2.2, v.seed+uint32(211+k))
	fx, fy, fz := ffloor(q[0]), ffloor(q[1]), ffloor(q[2])
	ix, iy, iz := uint32(int32(fx)), uint32(int32(fy)), uint32(int32(fz))
	var h float32
	for dz := int32(-1); dz <= 1; dz++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dx := int32(-1); dx <= 1; dx++ {
				hh := hash3(ix+uint32(dx), iy+uint32(dy), iz+uint32(dz), v.seed+101+uint32(k))
				id := float32(hh>>24) / 255
				if id > dens {
					continue
				}
				jx := float32(hh&255)/255*0.8 + 0.1
				jy := float32((hh>>8)&255)/255*0.8 + 0.1
				jz := float32((hh>>16)&255)/255*0.8 + 0.1
				ex := float32(dx) + jx - (q[0] - fx)
				ey := float32(dy) + jy - (q[1] - fy)
				ez := float32(dz) + jz - (q[2] - fz)
				d2 := ex*ex + ey*ey + ez*ez
				// the radius, in grid units: most craters are small, a few are large
				u := id / max(dens, 0.05)
				r := size * 0.5 * (0.22 + 0.78*u*u) * (0.8 + 0.4*wob)
				if d2 > r*r*5.8 {
					continue
				}
				d := sqrt32(d2) / max(r, 0.02)
				h += craterProfile(d, ejecta, u)
			}
		}
	}
	return h
}

// craterProfile is the section of a crater at d, its distance from the middle in radii of its rim.
func craterProfile(d, ejecta, u float32) float32 {
	var h float32
	if d < 1 {
		h = -(1 - bstep(0.42, 1, d))
		if u > 0.7 { // the large ones have a central peak
			h += 0.35 * float32(math.Exp(-float64(d*d)/0.02))
		}
	}
	g := (d - 1) / 0.15
	h += 0.55 * float32(math.Exp(float64(-g*g)))
	if d > 1 {
		h += ejecta * 0.3 * float32(math.Exp(float64(-(d-1)*2.6)))
	}
	return h
}

// tectonic is how much of a point is crack, and how much is warm rock beside one, for a world of plates (a molten or a
// volcanic one): the plates are the cells of a field warped by fractal noise at three sizes, and the cracks are the edges of
// the cells.
func (v *BodyView) tectonic(p vec3f) (crack, warm float32) {
	t := v.T
	w, f := t[mud3de.RowLava][0], t[mud3de.RowLava][2]
	scales := [3][3]float32{{1, 1, 1}, {2.7, 0.75, 0.6}, {7.1, 0.5, 0.35}} // frequency, width and weight of each size
	for i, sc := range scales {
		fi := float32(i)
		q := p.scale(f * sc[0]).add(seedOff(v.seed, 55+7*fi))
		o := fi * 7.3
		wv := vec3f{
			fbm(q[0]*0.7+o, q[1]*0.7+3.1, q[2]*0.7+1.7, v.seed+uint32(3+i), 4, 0.55),
			fbm(q[0]*0.7+9.2, q[1]*0.7+o, q[2]*0.7+5.3, v.seed+uint32(5+i), 4, 0.55),
			fbm(q[0]*0.7+2.6, q[1]*0.7+8.4, q[2]*0.7+o, v.seed+uint32(7+i), 4, 0.55),
		}
		q = q.add(wv.scale(1.15))
		f1, f2, _ := cell(q[0], q[1], q[2], v.seed+31+uint32(i))
		e := f2 - f1
		// the crack is wider in some places and narrower in others
		wn := 0.5 + 0.95*(0.5+0.5*gnoise(q[0]*3+1.1, q[1]*3+2.2, q[2]*3+3.3, v.seed+uint32(41+i)))
		ww := max(w*sc[1]*wn, 0.01)
		crack = max(crack, (1-bstep(0, ww, e))*sc[2])
		warm = max(warm, float32(math.Exp(float64(-e*e/(ww*ww*7))))*sc[2])
	}
	// lakes of melt between the plates
	o := seedOff(v.seed, 83)
	lake := bstep(0.74, 0.9, 0.5+0.5*fbm(p[0]*f*0.55+o[0], p[1]*f*0.55+o[1], p[2]*f*0.55+o[2], v.seed+59, 5, 0.5))
	warm = max(warm, lake*0.4)
	return
}

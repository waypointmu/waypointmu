// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import "math"

// zframing is where a drawing puts the model: pixels per model unit and the pixel the model's origin lands on.
type zframing struct{ s, cx, cy float32 }

// frame places the model in a W by H buffer. A model that fits at the usual scale, centred on its origin, is drawn
// exactly so. One that would leave the frame, or sits far to one side of it, is moved toward the middle of what this
// view shows and, only if it is still too big, drawn smaller. The result changes smoothly as the view turns. Zoom
// applies after fitting, so zooming in crops on purpose.
func (r *ZRenderer) frame(o ZOptions, W, H int, right, up [3]float32) zframing {
	m := r.m
	zoom := o.Zoom
	if zoom <= 0 {
		zoom = 1
	}
	// the usual camera, divided in float32 so a model that fits draws bit for bit as it did before fitting existed
	usual := func(z float64) zframing {
		return zframing{float32(z*0.46*math.Min(float64(W), float64(H)*4/3)) / m.Radius, float32(W) / 2, float32(H) / 2}
	}
	if o.Extent > 0 {
		return zframing{float32(float64(W) / (2 * o.Extent) * zoom), float32(W) / 2, float32(H) / 2}
	}
	s := float64(usual(1).s)
	if o.NoFit || len(m.vx) == 0 {
		return usual(zoom)
	}
	u0, u1, v0, v1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	add := func(x, y, z, pad float32) {
		u := float64(right[0]*x + right[1]*y + right[2]*z)
		v := float64(up[0]*x + up[1]*y + up[2]*z)
		p := float64(pad)
		u0, u1 = math.Min(u0, u-p), math.Max(u1, u+p)
		v0, v1 = math.Min(v0, v-p), math.Max(v1, v+p)
	}
	for i := range m.vx {
		add(m.vx[i], m.vy[i], m.vz[i], 0)
	}
	// Lights count, at the 0.9 of their radius they are drawn with: one that sits outside the hull moves or shrinks the
	// whole model, on purpose, so that no light is cut by the frame.
	for _, g := range m.glows {
		add(g.at[0], g.at[1], g.at[2], g.r*0.9)
	}
	margin := math.Max(1.5, 0.015*math.Min(float64(W), float64(H)))
	aw, ah := float64(W)-2*margin, float64(H)-2*margin
	k := s
	if u1 > u0 {
		k = math.Min(k, aw/(u1-u0))
	}
	if v1 > v0 {
		k = math.Min(k, ah/(v1-v0))
	}
	// the model point, along one screen axis, that goes to the middle of the frame
	// over and off say how badly the view sits in the frame at the usual scale s, which decides how far to centre it;
	// the fitted k would not do, since after shrinking nothing overflows by it. least is a move on screen, so it uses k.
	middle := func(lo, hi, avail float64) float64 {
		half := avail / 2
		c := (lo + hi) / 2
		over := math.Max(-lo, hi)*s/half - 1
		off := math.Abs(c) * s / half
		w := math.Max(clampUnit(over/0.15), clampUnit((off-0.15)/0.15))
		least := math.Min(math.Max(0, hi-half/k), lo+half/k) // the smallest move that keeps it inside
		return least + w*(c-least)
	}
	ou, ov := middle(u0, u1, aw), middle(v0, v1, ah)
	if k == s && ou == 0 && ov == 0 {
		return usual(zoom)
	}
	k *= zoom
	return zframing{float32(k), float32(float64(W)/2 - k*ou), float32(float64(H)/2 + k*ov)}
}

func clampUnit(x float64) float64 { return math.Max(0, math.Min(1, x)) }

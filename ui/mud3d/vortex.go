// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// The vortex (gmcpkg/mud3d FORMAT.md, "The vortex"): a disc of swirling light, drawn per pixel. Each pixel's ray meets
// the disc (or its funnel), the point gives a radius and an angle, and the colour comes from the arms, the colour ramp
// over the radius, the core, and the ring and flash when their state is asked for.

import (
	"image"
	"math"
	"slices"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

type vortexData struct {
	r, tilt, twist, falloff, funnel, contrast, phase float64
	arms                                             int
	stops                                            []m3.VortexStop
	core                                             *m3.VortexCore
	ring                                             *m3.VortexRing
	flash                                            *m3.VortexFlash
}

func newVortex(x *m3.Vortex) *vortexData {
	if x == nil {
		return nil
	}
	return &vortexData{r: x.Radius, tilt: x.Tilt, twist: x.Twist, falloff: x.Falloff, funnel: x.Funnel, contrast: x.Contrast, phase: x.Phase,
		arms: x.Arms, stops: x.Stops, core: x.Core, ring: x.Ring, flash: x.Flash}
}

type vortexView struct {
	d               *vortexData
	ramps           []ramp
	right, up, dir  vec
	axis            vec
	ct, st          float64
	ringOn, flashOn bool
}

func (v *vortexView) body(p vec) vec {
	return vec{p[0], v.ct*p[1] + v.st*p[2], -v.st*p[1] + v.ct*p[2]}
}

// height is how far the funnel sinks the disc at radius fraction rho (0 at the rim).
func (v *vortexView) height(rho float64) float64 {
	if v.d.funnel == 0 {
		return 0
	}
	k := 1 - math.Min(1, rho)
	return -v.d.funnel * v.d.r * 0.8 * k * k
}

func (v *vortexView) shade(u, w float64) (rgb, float64) {
	d := v.d
	o := vec{u*v.right[0] + w*v.up[0], u*v.right[1] + w*v.up[1], u*v.right[2] + w*v.up[2]}
	den := dot(v.dir, v.axis)
	if math.Abs(den) < 0.02 {
		return rgb{}, 0
	}
	oa := dot(o, v.axis)
	rho := 0.0
	var p vec
	h := 0.0
	for range 5 {
		t := (h - oa) / den
		p = vec{o[0] + t*v.dir[0], o[1] + t*v.dir[1], o[2] + t*v.dir[2]}
		pb := v.body(p)
		rho = math.Hypot(pb[0], pb[1]) / d.r
		h = v.height(rho)
	}
	pb := v.body(p)
	if rho >= 1 {
		return rgb{}, 0
	}
	theta := math.Atan2(pb[1], pb[0]) + d.phase*math.Pi/180
	arm := 0.5
	if d.arms > 0 {
		arm = 0.5 + 0.5*math.Cos(float64(d.arms)*(theta-d.twist*(1-rho)))
		arm = arm * arm * (3 - 2*arm)
	}
	t := 0.5 + 0.5*d.contrast*(2*arm-1)*0.9
	// the colour ramp over the radius
	at := func(s m3.VortexStop) rgb { return rampAt(&v.ramps[s.Slot].c, float32(t)) }
	var c rgb
	switch {
	case rho <= d.stops[0].At:
		c = at(d.stops[0])
	case rho >= d.stops[len(d.stops)-1].At:
		c = at(d.stops[len(d.stops)-1])
	default:
		for i := 1; i < len(d.stops); i++ {
			if rho <= d.stops[i].At {
				a, b := d.stops[i-1], d.stops[i]
				c = blend(at(a), at(b), float32((rho-a.At)/(b.At-a.At)))
				break
			}
		}
	}
	alpha := math.Pow(1-rho, d.falloff) * 1.4
	alpha = math.Min(1, alpha) * (1 - d.contrast*0.55*(1-arm))
	if d.funnel > 0 {
		k := float32(1 - 0.4*d.funnel*math.Pow(1-rho, 1.4))
		c = rgb{c[0] * k, c[1] * k, c[2] * k}
	}
	hi := func(slot uint16) rgb { return rampAt(&v.ramps[slot].c, 1) }
	if k := d.core; k != nil {
		f := k.Strength * math.Exp(-math.Pow(rho/k.Size, 2)*3)
		c = blend(c, hi(k.Slot), float32(math.Min(1, f)))
		alpha = math.Max(alpha, math.Min(1, f))
	}
	if r := d.ring; r != nil && v.ringOn {
		x := (rho - r.At) / r.Width
		f := r.Strength * math.Exp(-x*x*2)
		c = blend(c, hi(r.Slot), float32(math.Min(1, f)))
		alpha = math.Max(alpha, math.Min(1, f))
	}
	if f := d.flash; f != nil && v.flashOn {
		k := f.Strength * math.Pow(1-rho, 0.6)
		c = blend(c, hi(f.Slot), float32(math.Min(1, k)))
		alpha = math.Max(alpha, math.Min(1, k*0.8))
	}
	return c, alpha
}

// paintVortex draws the vortex over base (the globe's picture, or a clear one).
func paintVortex(m *Model, g *geometry, v View, ramps []ramp, base *image.NRGBA) *image.NRGBA {
	if base == nil {
		base = image.NewNRGBA(image.Rect(0, 0, g.w, g.h))
	}
	d := m.vortex
	a, e := float64(v.Az)*math.Pi/180, float64(v.El)*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	vv := &vortexView{d: d, ramps: ramps, right: vec{sa, -ca, 0}, up: vec{-se * ca, -se * sa, ce}, dir: vec{ce * ca, ce * sa, se}}
	tilt := d.tilt * math.Pi / 180
	vv.ct, vv.st = math.Cos(tilt), math.Sin(tilt)
	vv.axis = vec{0, -vv.st, vv.ct}
	on := func(z string) bool { return z == "" || slices.Contains(v.Damage, z) }
	if d.ring != nil {
		vv.ringOn = on(d.ring.Zone)
	}
	if d.flash != nil {
		vv.flashOn = on(d.flash.Zone)
	}
	cx, cy := float64(g.w)/2, float64(g.h)/2
	reach := d.r*float64(g.s) + 3
	box := image.Rect(int(cx-reach), int(cy-reach), int(cx+reach)+1, int(cy+reach)+1).Intersect(base.Rect)
	n := 3
	switch {
	case g.w > 640:
		n = 1
	case g.w > 224:
		n = 2
	}
	inv := 1 / float64(g.s)
	rows := func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			out := base.Pix[y*base.Stride:]
			for x := box.Min.X; x < box.Max.X; x++ {
				var sr, sg, sb, sa float64
				for j := range n {
					for i := range n {
						px := float64(x) + (float64(i)+0.5)/float64(n) - cx
						py := cy - (float64(y) + (float64(j)+0.5)/float64(n))
						c, al := vv.shade(px*inv, py*inv)
						if al > 0 {
							sr, sg, sb, sa = sr+float64(c[0])*al, sg+float64(c[1])*al, sb+float64(c[2])*al, sa+al
						}
					}
				}
				if sa == 0 {
					continue
				}
				al := sa / float64(n*n)
				over(out[4*x:4*x+4:4*x+4], rgb{float32(sr / sa), float32(sg / sa), float32(sb / sa)}, float32(al))
			}
		}
	}
	bands(box, rows)
	return base
}

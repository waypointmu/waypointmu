// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// The globe (gmcpkg/mud3d FORMAT.md, "The globe"): a ball drawn from a grid of slot numbers. It is drawn
// per pixel at paint time: each pixel's ray meets the ball, the point is turned into longitude and latitude, and the
// grid is sampled there, so the ball is smooth at any size and turns with the view. Shading is the reader's: the
// slot's highlight, mid and shadow colours by how much the point faces the light, the edge darkened, clouds laid
// over, and the ring (a flat disc in the equator) passing in front of and behind the ball, with the ball's shadow on it.

import (
	"image"
	"math"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

// globeData is the globe laid out for drawing.
type globeData struct {
	r, squash, tilt      float64
	rings, seg           int
	cells                []uint8
	smooth, warp, limb   float64
	light                *[2]float64
	unlit                bool
	coronaSlot           int // -1: none
	coronaSize           float64
	coronaPower          float64
	cloudSlot            int // -1: none
	cloudRings, cloudSeg int
	clouds               []uint8
	ringSlot             int // -1: none
	ringIn, ringOut      float64
	ringBands            []uint8
}

func newGlobe(g *m3.Globe) *globeData {
	if g == nil {
		return nil
	}
	d := &globeData{r: g.Radius, squash: g.Squash, tilt: g.Tilt, rings: g.Rings, seg: g.Seg, cells: g.Cells,
		smooth: g.Smooth, warp: g.Warp, limb: g.Limb, light: g.Light, unlit: g.Unlit, cloudSlot: -1, ringSlot: -1, coronaSlot: -1}
	if c := g.Corona; c != nil {
		d.coronaSlot, d.coronaSize, d.coronaPower = int(c.Slot), c.Size, c.Strength
	}
	if c := g.Clouds; c != nil {
		d.cloudSlot, d.cloudRings, d.cloudSeg, d.clouds = int(c.Slot), c.Rings, c.Seg, c.Cells
	}
	if r := g.Ring; r != nil {
		d.ringSlot, d.ringIn, d.ringOut, d.ringBands = int(r.Slot), r.Inner, r.Outer, r.Bands
	}
	return d
}

// extent is how far from its centre the globe reaches, in model units.
func (d *globeData) extent() float64 {
	e := d.r
	if d.ringSlot >= 0 {
		e = d.r * d.ringOut
	}
	if d.coronaSlot >= 0 {
		e = max(e, d.r*d.coronaSize)
	}
	return e
}

func smoothstep(lo, hi, x float64) float64 {
	if hi == lo {
		if x < lo {
			return 0
		}
		return 1
	}
	t := math.Max(0, math.Min(1, (x-lo)/(hi-lo)))
	return t * t * (3 - 2*t)
}

// hash2 is a deterministic value in 0..1 for a lattice point.
func hash2(x, y int) float64 {
	h := uint32(x)*0x27d4eb2d ^ uint32(y)*0x165667b1
	h ^= h >> 15
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return float64(h) / 4294967295
}

// vnoise is smooth value noise, 0..1.
func vnoise(x, y float64) float64 {
	ix, iy := math.Floor(x), math.Floor(y)
	fx, fy := x-ix, y-iy
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	a, b := hash2(int(ix), int(iy)), hash2(int(ix)+1, int(iy))
	c, e := hash2(int(ix), int(iy)+1), hash2(int(ix)+1, int(iy)+1)
	return (a*(1-fx)+b*fx)*(1-fy) + (c*(1-fx)+e*fx)*fy
}

// bspline is the four weights of a cubic B-spline for a fraction t: a smooth kernel, so the blended map has no corners.
func bspline(t float64) [4]float64 {
	t2, t3 := t*t, t*t*t
	return [4]float64{(1 - 3*t + 3*t2 - t3) / 6, (4 - 6*t2 + 3*t3) / 6, (1 + 3*t + 3*t2 - 3*t3) / 6, t3 / 6}
}

// sample is the colour of the grid at a position given in cells: x round (wrapping), y from the north pole.
// smooth 0 is the flat colour of the cell; above it, each slot's cells are blurred into a weight, the weights are
// raised to a power (high: a crisp edge that follows a smooth curve; 1: colours run into each other) and the
// colours mixed by them.
func (d *globeData) sample(ramps []ramp, x, y, t float64, smooth float64) rgb {
	if d.warp > 0 {
		x += (vnoise(x*0.33, y*0.33) - 0.5) * 2 * d.warp * 1.6
		y += (vnoise(x*0.33+17.3, y*0.33+5.1) - 0.5) * 2 * d.warp * 1.6
	}
	cell := func(xi, yi int) uint8 {
		xi = ((xi % d.seg) + d.seg) % d.seg
		yi = max(0, min(d.rings-1, yi))
		return d.cells[yi*d.seg+xi]
	}
	if smooth <= 0.001 {
		return rampAt(&ramps[cell(int(math.Floor(x)), int(math.Floor(y)))].c, float32(t))
	}
	fx, fy := x-0.5, y-0.5
	x0, y0 := math.Floor(fx), math.Floor(fy)
	wx, wy := bspline(fx-x0), bspline(fy-y0)
	var slots [16]uint8
	var weights [16]float64
	n := 0
	for j := range 4 {
		for i := range 4 {
			s := cell(int(x0)+i-1, int(y0)+j-1)
			w := wx[i] * wy[j]
			k := 0
			for k < n && slots[k] != s {
				k++
			}
			if k == n {
				slots[n], weights[n] = s, 0
				n++
			}
			weights[k] += w
		}
	}
	if n == 1 {
		return rampAt(&ramps[slots[0]].c, float32(t))
	}
	p := 1 + 40*math.Pow(1-smooth, 3)
	var sum float64
	for k := range n {
		weights[k] = math.Pow(weights[k], p)
		sum += weights[k]
	}
	var out rgb
	for k := range n {
		c := rampAt(&ramps[slots[k]].c, float32(t))
		w := float32(weights[k] / sum)
		out = rgb{out[0] + c[0]*w, out[1] + c[1]*w, out[2] + c[2]*w}
	}
	return out
}

// density is the cloud cover, 0..1, at a position in the cloud grid's cells.
func (d *globeData) density(x, y float64) float64 {
	fx, fy := x-0.5, y-0.5
	x0, y0 := math.Floor(fx), math.Floor(fy)
	wx, wy := bspline(fx-x0), bspline(fy-y0)
	var sum float64
	for j := range 4 {
		for i := range 4 {
			xi := ((int(x0)+i-1)%d.cloudSeg + d.cloudSeg) % d.cloudSeg
			yi := max(0, min(d.cloudRings-1, int(y0)+j-1))
			sum += wx[i] * wy[j] * float64(d.clouds[yi*d.cloudSeg+xi]) / 255
		}
	}
	return sum
}

type vec [3]float64

func dot(a, b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func norm(a vec) vec {
	l := math.Sqrt(dot(a, a))
	if l == 0 {
		return a
	}
	return vec{a[0] / l, a[1] / l, a[2] / l}
}

// view is what the per-pixel work needs of one drawing.
type globeView struct {
	d              *globeData
	ramps          []ramp
	right, up, dir vec
	light, axis    vec
	ct, st         float64 // cosine and sine of the tilt
	k              float64 // polar radius over equatorial
	halo           rgb
	hasHalo        bool
	edge           float64
	pixel          float64 // model units in one pixel
}

func newGlobeView(m *Model, ramps []ramp, az, el int, scale float64) *globeView {
	d := m.globe
	a, e := float64(az)*math.Pi/180, float64(el)*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	v := &globeView{d: d, ramps: ramps}
	v.right = vec{sa, -ca, 0}
	v.up = vec{-se * ca, -se * sa, ce}
	v.dir = vec{ce * ca, ce * sa, se}
	if d.light != nil {
		la, le := d.light[0]*math.Pi/180, d.light[1]*math.Pi/180
		v.light = vec{math.Cos(le) * math.Cos(la), math.Cos(le) * math.Sin(la), math.Sin(le)}
	} else {
		v.light = norm(vec{-0.42*v.right[0] + 0.6*v.up[0] + 0.68*v.dir[0], -0.42*v.right[1] + 0.6*v.up[1] + 0.68*v.dir[1], -0.42*v.right[2] + 0.6*v.up[2] + 0.68*v.dir[2]})
	}
	tilt := d.tilt * math.Pi / 180
	v.ct, v.st = math.Cos(tilt), math.Sin(tilt)
	v.axis = vec{0, -v.st, v.ct}
	v.k = 1 - d.squash
	v.halo, v.hasHalo = m.halo, m.haloR != 0
	v.edge = d.smooth
	v.pixel = 1 / scale
	return v
}

// body turns a point of the world into the ball's own frame.
func (v *globeView) body(p vec) vec {
	return vec{p[0], v.ct*p[1] + v.st*p[2], -v.st*p[1] + v.ct*p[2]}
}

// hit is the nearest point where the ray from (u, w) along dir meets the ball, as the distance t along dir
// (larger is nearer the viewer), or false.
func (v *globeView) hit(u, w float64) (float64, bool) {
	r := v.d.r
	o := vec{u*v.right[0] + w*v.up[0], u*v.right[1] + w*v.up[1], u*v.right[2] + w*v.up[2]}
	// the ellipsoid is the unit ball squeezed along the axis: scale the ray's coordinates in the body frame
	ob, db := v.body(o), v.body(v.dir)
	ob[2] /= v.k
	db[2] /= v.k
	a := dot(db, db)
	b := dot(ob, db)
	c := dot(ob, ob) - r*r
	disc := b*b - a*c
	if disc < 0 {
		return 0, false
	}
	return (-b + math.Sqrt(disc)) / a, true
}

// pixel is the colour and cover of one sample at (u, w) model units from the centre.
func (v *globeView) shade(u, w float64) (c rgb, alpha float64) {
	d := v.d
	r := d.r
	o := vec{u*v.right[0] + w*v.up[0], u*v.right[1] + w*v.up[1], u*v.right[2] + w*v.up[2]}
	ts, onBall := v.hit(u, w)
	var out rgb
	var cover float64
	if onBall {
		p := vec{o[0] + ts*v.dir[0], o[1] + ts*v.dir[1], o[2] + ts*v.dir[2]}
		pb := v.body(p)
		q := vec{pb[0] / r, pb[1] / r, pb[2] / (r * v.k)} // on the unit sphere
		lat := math.Asin(math.Max(-1, math.Min(1, q[2])))
		lon := math.Atan2(q[1], q[0])
		// the outward normal of the ellipsoid, in the world
		nb := norm(vec{pb[0], pb[1], pb[2] / (v.k * v.k)})
		n := vec{nb[0], v.ct*nb[1] - v.st*nb[2], v.st*nb[1] + v.ct*nb[2]}
		diffuse := dot(n, v.light)
		facing := math.Max(0, dot(n, v.dir))
		t := 0.12 + 0.88*math.Max(0, math.Min(1, (diffuse+0.12)/1.0))
		if d.unlit {
			t = 0.62 + 0.3*facing
		}
		x := (lon/(2*math.Pi) + 0.5) * float64(d.seg)
		y := (0.5 - lat/math.Pi) * float64(d.rings)
		out = d.sample(v.ramps, x, y, t, v.edge)
		if d.cloudSlot >= 0 {
			cx := (lon/(2*math.Pi) + 0.5) * float64(d.cloudSeg)
			cy := (0.5 - lat/math.Pi) * float64(d.cloudRings)
			a := smoothstep(0.42, 0.58, d.density(cx, cy)) * 0.92
			if a > 0 {
				out = blend(out, rampAt(&v.ramps[d.cloudSlot].c, float32(math.Min(1, t+0.08))), float32(a))
			}
		}
		// the edge darkens, and a lit rim takes the halo's colour
		if d.limb > 0 {
			k := 1 - d.limb*0.62*math.Pow(1-facing, 2)
			out = rgb{out[0] * float32(k), out[1] * float32(k), out[2] * float32(k)}
		}
		if v.hasHalo && !d.unlit {
			rim := math.Pow(1-facing, 3) * smoothstep(-0.3, 0.4, diffuse) * 0.55
			out = blend(out, v.halo, float32(rim))
		}
		cover = 1
	}
	if d.coronaSlot >= 0 && !onBall {
		// the glow round the ball: bright at its edge, gone at its reach
		rho := math.Max(1, math.Sqrt(u*u+w*w)/r) // a squashed ball leaves a gap inside the circle: the glow starts at once
		if rho < d.coronaSize {
			k := 1 - (rho-1)/(d.coronaSize-1)
			a := d.coronaPower * k * k * k
			out = rampAt(&v.ramps[d.coronaSlot].c, float32(0.55+0.4*k))
			if a > 0.003 {
				cover = a
			}
		}
	}
	if d.ringSlot >= 0 {
		if rc, ra, tr, ok := v.ring(o); ok && (!onBall || tr > ts) {
			if cover == 0 {
				return rc, ra
			}
			out = blend(out, rc, float32(ra))
		}
	}
	return out, cover
}

// ring is the ring's colour and opacity where the ray from o meets the equatorial plane, and how far along dir.
func (v *globeView) ring(o vec) (c rgb, alpha, t float64, ok bool) {
	d := v.d
	den := dot(v.dir, v.axis)
	if math.Abs(den) < 1e-4 {
		return
	}
	t = -dot(o, v.axis) / den
	h := vec{o[0] + t*v.dir[0], o[1] + t*v.dir[1], o[2] + t*v.dir[2]}
	rho := math.Sqrt(dot(h, h)) / d.r
	soft := math.Max(0.002, 1.2*v.pixel/d.r)
	if rho < d.ringIn-soft || rho > d.ringOut+soft {
		return
	}
	alpha = smoothstep(d.ringIn-soft, d.ringIn+soft, rho) * (1 - smoothstep(d.ringOut-soft, d.ringOut+soft, rho))
	if n := len(d.ringBands); n > 0 {
		f := (rho - d.ringIn) / (d.ringOut - d.ringIn) * float64(n)
		i := int(math.Max(0, math.Min(float64(n-1), math.Floor(f-0.5))))
		j := min(n-1, i+1)
		fr := math.Max(0, math.Min(1, f-0.5-float64(i)))
		alpha *= (float64(d.ringBands[i])*(1-fr) + float64(d.ringBands[j])*fr) / 255
	}
	if alpha < 0.004 {
		return
	}
	lit := math.Abs(dot(v.axis, v.light))
	shade := 0.3 + 0.55*lit
	// the ball's shadow: the point is dark when the ball is between it and the light
	if b := dot(h, v.light); b < 0 {
		hb, lb := v.body(h), v.body(v.light)
		hb[2] /= v.k
		lb[2] /= v.k
		a := dot(lb, lb)
		bb := dot(hb, lb)
		cc := dot(hb, hb) - d.r*d.r
		if bb*bb-a*cc > 0 && bb < 0 {
			shade *= 0.32
		}
	}
	c = rampAt(&v.ramps[d.ringSlot].c, float32(math.Min(1, shade)))
	ok = true
	return
}

// paintBall draws the globe under whatever else the model has: the image is the model's own picture size.
func paintBall(m *Model, g *geometry, v View, ramps []ramp) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, g.w, g.h))
	gv := newGlobeView(m, ramps, v.Az, v.El, float64(g.s))
	cx, cy := float64(g.w)/2, float64(g.h)/2
	reach := m.globe.extent()*float64(g.s) + 3
	box := image.Rect(int(cx-reach), int(cy-reach), int(cx+reach)+1, int(cy+reach)+1).Intersect(img.Rect)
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
			out := img.Pix[y*img.Stride:]
			for x := box.Min.X; x < box.Max.X; x++ {
				var sr, sg, sb, sa float64
				for j := range n {
					for i := range n {
						px := float64(x) + (float64(i)+0.5)/float64(n) - cx
						py := cy - (float64(y) + (float64(j)+0.5)/float64(n))
						c, a := gv.shade(px*inv, py*inv)
						if a > 0 {
							sr, sg, sb, sa = sr+float64(c[0])*a, sg+float64(c[1])*a, sb+float64(c[2])*a, sa+a
						}
					}
				}
				if sa == 0 {
					continue
				}
				p := out[4*x : 4*x+4 : 4*x+4]
				p[0], p[1], p[2] = uint8(math.Min(255, sr/sa+0.5)), uint8(math.Min(255, sg/sa+0.5)), uint8(math.Min(255, sb/sa+0.5))
				p[3] = uint8(math.Min(255, sa/float64(n*n)*255+0.5))
			}
		}
	}
	bands(box, rows)
	return img
}

// compose puts the solids' picture over the globe's.
func compose(base, top *image.NRGBA, box image.Rectangle) {
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			t := top.Pix[y*top.Stride+4*x:][:4]
			if t[3] == 0 {
				continue
			}
			over(base.Pix[y*base.Stride+4*x:][:4], rgb{float32(t[0]), float32(t[1]), float32(t[2])}, float32(t[3])/255)
		}
	}
}

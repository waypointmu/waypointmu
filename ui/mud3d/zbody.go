// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"

	"github.com/waypointmu/gmcpkg/mud3de"
)

// Planets and stars, drawn per pixel from a recipe (gmcpkg/mud3de Body). This is the reference of the algorithm: the shader
// in frontend/src/lib/planetGL.ts is a line-for-line copy of it, and both read the same 64-row table.
//
// The picture is orthographic, in units of the body's radius: x right, y up, z away from the camera, (0,0) the middle of the
// body. A point q = (x, y) of the picture sees the sphere where x*x + y*y <= 1, and the sphere's normal there is
// n = (x, y, -sqrt(1-x*x-y*y)).

func sqrt32(x float32) float32  { return float32(math.Sqrt(float64(x))) }
func clamp01(x float32) float32 { return max(0, min(1, x)) }
func bstep(a, b, x float32) float32 {
	t := clamp01((x - a) / (b - a))
	return t * t * (3 - 2*t)
}
func mix(a, b, t float32) float32 { return a + (b-a)*t }

type vec3f [3]float32

func (a vec3f) dot(b vec3f) float32 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func mix3(a, b vec3f, t float32) vec3f {
	return vec3f{mix(a[0], b[0], t), mix(a[1], b[1], t), mix(a[2], b[2], t)}
}
func (a vec3f) scale(k float32) vec3f { return vec3f{a[0] * k, a[1] * k, a[2] * k} }
func (a vec3f) add(b vec3f) vec3f     { return vec3f{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec3f) mul(b vec3f) vec3f     { return vec3f{a[0] * b[0], a[1] * b[1], a[2] * b[2]} }
func norm3(a vec3f) vec3f {
	l := sqrt32(a.dot(a))
	if l == 0 {
		return a
	}
	return a.scale(1 / l)
}

// BodyView is one view of a body: how it is turned, where the light is, the time, and how fine the noise need be.
type BodyView struct {
	T               *[mud3de.Rows][4]float32
	Star            bool
	seed            uint32
	rows            [3]vec3f // local x, local y, and the pole (local z), in view axes: local = rows . n
	pole            vec3f
	L               vec3f   // toward the light, in view axes
	Time            float32 // seconds
	Oct             int     // the most octaves of noise to use; 0 means all the recipe asks for (a small body on the screen need not)
	pxR             float32 // pixels per radius, for the softness of an edge
	tilt, incl, phi float32
	Maps            *BodyMaps // painted maps to wrap on the body instead of working the recipe out per pixel; nil: the recipe
}

// NewBodyView turns a body: spin is an extra turn about its pole, in radians (the table's own spin comes first).
func NewBodyView(b *mud3de.Body, light [3]float32, spin float32, timeS float32, pxPerRadius float32) *BodyView {
	t := &b.Table
	v := &BodyView{T: t, Star: b.Star, seed: uint32(t[mud3de.RowHead][1]), Time: timeS, pxR: pxPerRadius}
	v.tilt, v.incl = t[mud3de.RowHead][2], t[mud3de.RowCrater2][2]
	if b.Star {
		v.incl = 0
	}
	v.phi = t[mud3de.RowHead][3] + spin
	v.L = norm3(vec3f(light))
	v.axes()
	return v
}

// AddInclination tips the pole toward the viewer by more radians (a planet's own inclination comes first).
func (v *BodyView) AddInclination(d float32) {
	if v.Star {
		return
	}
	v.incl = max(-1.4, min(1.4, v.incl+d))
	v.axes()
}

func (v *BodyView) axes() {
	st, ct := float32(math.Sin(float64(v.tilt))), float32(math.Cos(float64(v.tilt)))
	si, ci := float32(math.Sin(float64(v.incl))), float32(math.Cos(float64(v.incl)))
	axis := vec3f{st * ci, ct * ci, -si}
	u := vec3f{-axis[1], axis[0], 0}
	if l := u.dot(u); l < 1e-8 {
		u = vec3f{1, 0, 0}
	}
	u = norm3(u)
	w := vec3f{axis[1]*u[2] - axis[2]*u[1], axis[2]*u[0] - axis[0]*u[2], axis[0]*u[1] - axis[1]*u[0]}
	sp, cp := float32(math.Sin(float64(v.phi))), float32(math.Cos(float64(v.phi)))
	v.rows[0] = u.scale(cp).add(w.scale(sp))
	v.rows[1] = u.scale(-sp).add(w.scale(cp))
	v.rows[2] = axis
	v.pole = axis
}

func (v *BodyView) local(n vec3f) vec3f {
	return vec3f{n.dot(v.rows[0]), n.dot(v.rows[1]), n.dot(v.rows[2])}
}

func (v *BodyView) octs(want float32) int {
	o := int(want + 0.5)
	if v.Oct > 0 && o > v.Oct {
		o = v.Oct
	}
	return o
}

func seedOff(seed uint32, k float32) vec3f {
	s := float32(seed)
	return vec3f{s*1.7 + 3.1 + k, s*2.3 + 7.7 - k, s*0.9 + 1.3 + 2*k}
}

func bramp(t *[mud3de.Rows][4]float32, row int, x float32) vec3f {
	n := int(t[row][0])
	if n == 0 {
		return vec3f{0.5, 0.5, 0.5}
	}
	first, last := t[row+1], t[row+n]
	if x <= first[0] {
		return vec3f{first[1], first[2], first[3]}
	}
	for i := 1; i < n; i++ {
		b := t[row+1+i]
		if x <= b[0] {
			a := t[row+i]
			k := (x - a[0]) / max(b[0]-a[0], 1e-5)
			return mix3(vec3f{a[1], a[2], a[3]}, vec3f{b[1], b[2], b[3]}, k)
		}
	}
	return vec3f{last[1], last[2], last[3]}
}

func rowRGB(t *[mud3de.Rows][4]float32, row int) vec3f { return vec3f{t[row][0], t[row][1], t[row][2]} }

// terrain is the height from 0 to 1 at a point of the sphere (a unit vector in the body's own axes), with craters.
func (v *BodyView) terrain(p vec3f, oct int) float32 {
	t := v.T
	f, gain, ridge, warp := t[mud3de.RowTerrain][0], t[mud3de.RowTerrain][2], t[mud3de.RowTerrain][3], t[mud3de.RowTerrain2][0]
	q := p.scale(f).add(seedOff(v.seed, 0))
	if warp > 0 {
		o := seedOff(v.seed, 5)
		w := vec3f{gnoise(q[0]*0.8+o[0], q[1]*0.8+o[1], q[2]*0.8+o[2], v.seed), gnoise(q[0]*0.8+o[1], q[1]*0.8+o[2], q[2]*0.8+o[0], v.seed), gnoise(q[0]*0.8+o[2], q[1]*0.8+o[0], q[2]*0.8+o[1], v.seed)}
		q = q.add(w.scale(warp))
	}
	n := fbm(q[0], q[1], q[2], v.seed, oct, gain)
	if ridge > 0 {
		n = mix(n, 1-2*abs32(n), ridge)
	}
	h := clamp01(0.5 + 0.8*n)
	if t[mud3de.RowCrater][3] > 0 {
		h += v.craters(p)
	}
	return h
}

func (v *BodyView) craters(p vec3f) float32 {
	t := v.T
	dens, size, depth := t[mud3de.RowCrater][0], t[mud3de.RowCrater][1], t[mud3de.RowCrater][2]
	f, ejecta := t[mud3de.RowCrater2][0], t[mud3de.RowCrater2][1]
	q := p.scale(f).add(seedOff(v.seed, 9))
	f1, _, id := cell(q[0], q[1], q[2], v.seed+101)
	if id > dens {
		return 0
	}
	r := size * (0.45 + 0.55*id/max(dens, 0.01))
	d := f1 / max(r*1.6, 0.02)
	bowl := -depth * 0.35 * (1 - bstep(0, 1, d)) * (1 - 0.35*bstep(0.55, 0.0, d))
	rim := depth * 0.18 * float32(math.Exp(-float64((d-1)*(d-1)/0.045)))
	return bowl + rim*(1+ejecta)
}

// cloudValue is the cloud density from 0 to 1 at a point of the sphere.
func (v *BodyView) cloudValue(p vec3f) float32 {
	t := v.T
	freq, oct := t[mud3de.RowClouds][1], v.octs(t[mud3de.RowClouds][2])
	stretch := t[mud3de.RowClouds2][1]
	a := v.Time * t[mud3de.RowClouds2][0] * 6.2831853
	ca, sa := float32(math.Cos(float64(a))), float32(math.Sin(float64(a)))
	x, y := p[0]*ca-p[1]*sa, p[0]*sa+p[1]*ca
	o := seedOff(v.seed, 21)
	c := fbm(x*freq+o[0], y*freq+o[1], p[2]*freq*stretch+o[2], v.seed+7, oct, 0.5)
	return clamp01(0.5 + 0.5*c)
}

// Pixel is what a body makes of one point of the picture: colour (straight, 0 to 1), how opaque it is, and whether the
// point is on the body or its ring (so it hides what is behind it and can be outlined) or only in its light.
type Pixel struct {
	R, G, B, A float32
	Solid      bool
}

// Shade draws the point (qx, qy), in radii from the body's middle.
func (v *BodyView) Shade(qx, qy float32) Pixel {
	if v.Star {
		return v.shadeStar(qx, qy)
	}
	return v.shadePlanet(qx, qy)
}

func (v *BodyView) ringAlpha(rr float32) (vec3f, float32) {
	t := v.T
	rin, rout := t[mud3de.RowRing][0], t[mud3de.RowRing][1]
	u := (rr - rin) / (rout - rin)
	if u < 0 || u > 1 {
		return vec3f{}, 0
	}
	n := int(t[mud3de.RowRingRamp][0])
	pos := func(i int) float32 { return t[mud3de.RowRingRamp+1+2*i][0] }
	var c vec3f
	var a float32
	switch {
	case u <= pos(0):
		c, a = vec3f{t[mud3de.RowRingRamp+1][1], t[mud3de.RowRingRamp+1][2], t[mud3de.RowRingRamp+1][3]}, t[mud3de.RowRingRamp+2][0]
	case u >= pos(n-1):
		i := n - 1
		c, a = vec3f{t[mud3de.RowRingRamp+1+2*i][1], t[mud3de.RowRingRamp+1+2*i][2], t[mud3de.RowRingRamp+1+2*i][3]}, t[mud3de.RowRingRamp+2+2*i][0]
	default:
		for i := 1; i < n; i++ {
			if u <= pos(i) {
				A, B := t[mud3de.RowRingRamp+2*i-1], t[mud3de.RowRingRamp+1+2*i]
				k := (u - A[0]) / max(B[0]-A[0], 1e-5)
				c = mix3(vec3f{A[1], A[2], A[3]}, vec3f{B[1], B[2], B[3]}, k)
				a = mix(t[mud3de.RowRingRamp+2*i][0], t[mud3de.RowRingRamp+2+2*i][0], k)
				break
			}
		}
	}
	// fine gaps: value noise on the radius (the shader does the same)
	x := u*70 + float32(v.seed)
	fi := ffloor(x)
	f := x - fi
	h0 := float32(hash3(uint32(int32(fi)), 0, 0, v.seed+3)>>8) / 16777216
	h1 := float32(hash3(uint32(int32(fi))+1, 0, 0, v.seed+3)>>8) / 16777216
	a *= clamp01(0.55 + 0.6*(0.5+0.5*(mix(h0, h1, f*f*(3-2*f))*2-1)))
	return c, clamp01(a)
}

// ringHit is where the ray along z through (qx, qy) meets the ring's plane (the planet's equator), if it does.
func (v *BodyView) ringHit(qx, qy float32) (tz, rr float32, ok bool) {
	az := v.pole[2]
	if abs32(az) < 1e-3 {
		return 0, 0, false
	}
	tz = -(qx*v.pole[0] + qy*v.pole[1]) / az
	return tz, sqrt32(qx*qx + qy*qy + tz*tz), true
}

func (v *BodyView) shadePlanet(qx, qy float32) Pixel {
	t := v.T
	r2 := qx*qx + qy*qy
	ringOn := t[mud3de.RowRing][3] > 0
	atmoOn := t[mud3de.RowAtmo][3] > 0
	var ring vec3f
	var ringA float32
	var ringT float32
	if ringOn {
		if tz, rr, ok := v.ringHit(qx, qy); ok {
			ring, ringA = v.ringAlpha(rr)
			ringT = tz
			if ringA > 0 {
				// the planet's shadow on the ring, and the side of the ring that the light is on
				P := vec3f{qx, qy, tz}
				b := P.dot(v.L)
				c := P.dot(P) - 1
				disc := b*b - c
				sh := float32(1)
				if disc > 0 && -b-sqrt32(disc) > 0 {
					sh = 0.12
				}
				side := abs32(v.pole.dot(v.L))
				ring = ring.scale(sh * (0.22 + 0.78*clamp01(side*1.5+0.3)))
			}
		}
	}
	if r2 > 1 {
		// outside the sphere: the ring, over the glow of the air
		var gr, gg, gb, ga float32
		if atmoOn {
			thick := t[mud3de.RowAtmo][0]
			r := sqrt32(r2)
			if r < 1+thick*1.35 {
				s := (r - 1) / (thick * 1.35)
				e := vec3f{qx / r, qy / r, 0}
				nl := e.dot(v.L)
				ga = (1 - s) * (1 - s) * (1 - s) * clamp01(nl*0.9+0.4) * 0.8
				col := rowRGB(t, mud3de.RowAtmoCol)
				gr, gg, gb = col[0], col[1], col[2]
			}
		}
		if ringA > 0 {
			a := ringA + ga*(1-ringA)
			k := ringA / a
			return Pixel{ring[0]*k + gr*(1-k), ring[1]*k + gg*(1-k), ring[2]*k + gb*(1-k), a, true}
		}
		return Pixel{gr, gg, gb, ga, false}
	}
	nz := sqrt32(1 - r2)
	n := vec3f{qx, qy, -nz}
	p := v.local(n)
	nl := n.dot(v.L)
	lit := clamp01(nl*1.1 + 0.08)
	sf := v.surface(p)
	col := sf.col
	if !sf.water && t[mud3de.RowBands][2] == 0 && sf.h > 0 {
		col = col.scale(v.relief(p, sf.h))
	}
	// the shadow of the ring on the planet
	if ringOn && t[mud3de.RowRing][2] > 0 {
		dl := v.pole.dot(v.L)
		if abs32(dl) > 1e-3 {
			ts := -n.dot(v.pole) / dl
			if ts > 0 {
				Q := n.add(v.L.scale(ts))
				_, a := v.ringAlpha(sqrt32(Q.dot(Q)))
				col = col.scale(1 - a*t[mud3de.RowRing][2]*0.9)
			}
		}
	}
	// clouds, and their shadow on the ground (the same clouds a little toward the light)
	var cl float32
	if t[mud3de.RowClouds2][2] > 0 {
		cl = v.cloudsAt(p)
		Ll := v.local(v.L)
		cs := v.cloudsAt(norm3(p.add(Ll.scale(0.035))))
		col = col.scale(1 - cs*t[mud3de.RowClouds][3]*0.55*(1-cl))
	}
	out := col.scale(0.06 + 0.94*lit)
	if sf.water {
		// the glint of the star on the sea
		hv := norm3(v.L.add(vec3f{0, 0, -1}))
		spec := float32(math.Pow(float64(max(0, n.dot(hv))), 70)) * 0.5 * (1 - cl)
		out = out.add(vec3f{spec, spec, spec})
	}
	if sf.emis != (vec3f{}) {
		e := sf.emis
		if t[mud3de.RowLights][3] > 0 && t[mud3de.RowLava][3] == 0 {
			// city lights show on the night side, and not under clouds
			night := 1 - bstep(-0.06, 0.22, nl)
			e = e.scale(night * (1 - cl*0.85))
		}
		out = out.add(e)
	}
	if cl > 0 {
		cc := vec3f{1, 1, 1}.scale(0.05 + 0.95*lit)
		cc = mix3(cc, vec3f{0.72, 0.74, 0.8}.scale(0.05+0.95*lit), 0.25)
		out = mix3(out, cc, cl*0.92)
	}
	if atmoOn {
		ac := rowRGB(t, mud3de.RowAtmoCol)
		rim := float32(math.Pow(float64(1-nz), 3)) * clamp01(nl+0.45)
		sc := t[mud3de.RowAtmo][1]
		term := float32(math.Exp(float64(-9*nl*nl))) * sc * (1 - nz) * 0.9
		out = out.add(ac.scale(rim*0.9*(0.6+sc*0.4) + term))
		if h := t[mud3de.RowAtmo][2]; h > 0 {
			out = mix3(out, ac.scale(0.35+0.65*lit), h*0.35*(1-nz)*0.8)
		}
	}
	px := Pixel{clamp01(out[0]), clamp01(out[1]), clamp01(out[2]), 1, true}
	// a ring passing in front
	if ringOn && ringA > 0 && ringT < -nz {
		px.R = mix(px.R, ring[0], ringA)
		px.G = mix(px.G, ring[1], ringA)
		px.B = mix(px.B, ring[2], ringA)
	}
	return px
}

func (v *BodyView) gasGiant(p vec3f) vec3f {
	t := v.T
	nb, turb, streak := t[mud3de.RowBands][0], t[mud3de.RowBands][1], t[mud3de.RowBands][3]
	o := seedOff(v.seed, 71)
	tn := fbm(p[0]*2.4+o[0], p[1]*2.4+o[1], p[2]*5+o[2], v.seed+19, v.octs(4), 0.5)
	pos := p[2]*nb*0.5 + turb*tn*0.5
	id := ffloor(pos)
	s := 0.5 + 0.5*float32(math.Sin(float64(pos*3.14159265)*2))
	hv := bhashf(uint32(int32(id)), 0, 0, v.seed+23)
	s = fract(s*0.6 + 0.4*hv)
	col := bramp(t, mud3de.RowBandRamp, s)
	if streak > 0 {
		sn := gnoise(p[0]*9+o[1], p[1]*9+o[2], p[2]*nb*1.3+o[0], v.seed+29)
		col = col.scale(1 + sn*0.55*streak)
	}
	if t[mud3de.RowStormCol][3] > 0 {
		lat := float32(math.Asin(float64(max(-1, min(1, p[2])))))
		lon := float32(math.Atan2(float64(p[1]), float64(p[0])))
		dlon := lon - t[mud3de.RowStorm][1]
		for dlon > math.Pi {
			dlon -= 2 * math.Pi
		}
		for dlon < -math.Pi {
			dlon += 2 * math.Pi
		}
		dlat := lat - t[mud3de.RowStorm][0]
		rx, ry := t[mud3de.RowStorm][2], t[mud3de.RowStorm][3]
		e := (dlon/rx)*(dlon/rx) + (dlat/ry)*(dlat/ry)
		if e < 1.4 {
			sw := t[mud3de.RowStormCol][3]
			ang := (1 - min(e, 1)) * sw * 3.14159
			ca, sa := float32(math.Cos(float64(ang))), float32(math.Sin(float64(ang)))
			ux, uy := dlon/rx, dlat/ry
			rx2, ry2 := ux*ca-uy*sa, ux*sa+uy*ca
			sn := gnoise(rx2*3.1+o[0], ry2*3.1+o[1], 0.5, v.seed+37)
			sc := rowRGB(t, mud3de.RowStormCol).scale(0.78 + 0.5*sn)
			col = mix3(col, sc, bstep(1.0, 0.35, e))
			edge := bstep(0.62, 0.9, e) * bstep(1.3, 0.95, e)
			col = col.scale(1 + 0.25*edge)
		}
	}
	return col
}

func fract(x float32) float32 { return x - ffloor(x) }

// starBase is the brightness of a star's surface at a point, from its granulation and its spots (1 is the plain colour).
func (v *BodyView) starBase(p vec3f) float32 {
	t := v.T
	if v.Maps != nil && v.Maps.Albedo != nil {
		u, vv := sphereUV(p)
		// the granulation shimmers: two reads a little apart, and the whole turns slowly
		a := v.Maps.Albedo.sample(u+v.Time*0.004, vv, v.lodFor(v.Maps.Albedo))[0]
		b := v.Maps.Albedo.sample(u-v.Time*0.007+0.31, vv, v.lodFor(v.Maps.Albedo))[0]
		return (a*0.6 + b*0.4) * 1.6
	}
	gf, ga := t[mud3de.RowStar][1], t[mud3de.RowStar][2]
	o := seedOff(v.seed, 81)
	g := fbm(p[0]*gf+o[0], p[1]*gf+o[1], p[2]*gf+o[2], v.seed+41, v.octs(4), 0.55)
	m := 1 + ga*g*1.3
	if sp := t[mud3de.RowStar2][1]; sp > 0 {
		s := 0.5 + 0.5*fbm(p[0]*2.6+o[2], p[1]*2.6+o[0], p[2]*2.6+o[1], v.seed+43, 3, 0.5)
		m *= 1 - bstep(0.7, 0.8, s)*sp*0.45
	}
	return m
}

func (v *BodyView) shadeStar(qx, qy float32) Pixel {
	t := v.T
	r2 := qx*qx + qy*qy
	core, edge := rowRGB(t, mud3de.RowStarCore), rowRGB(t, mud3de.RowStarEdge)
	cs, ck := t[mud3de.RowStar][3], t[mud3de.RowStar2][0]
	cc := rowRGB(t, mud3de.RowAtmoCol)
	if r2 <= 1 {
		nz := sqrt32(1 - r2)
		n := vec3f{qx, qy, -nz}
		p := v.local(n)
		mu := nz
		limb := 1 - t[mud3de.RowStar][0]*(1-mu)
		base := mix3(edge, core, float32(math.Pow(float64(mu), 0.6)))
		base = base.scale(v.starBase(p))
		c := base.scale(limb * 1.12)
		return Pixel{clamp01(c[0]), clamp01(c[1]), clamp01(c[2]), 1, true}
	}
	r := sqrt32(r2)
	d := (r - 1) / max(cs, 0.01)
	var a float32
	if d < 6 {
		glow := float32(math.Exp(float64(-d * ck)))
		ang := float32(math.Atan2(float64(qy), float64(qx)))
		fl := float32(math.Sin(float64(ang*5+v.Time*0.3+float32(v.seed))))*0.5 + float32(math.Sin(float64(ang*11-v.Time*0.2)))*0.25
		glow *= 1 + 0.5*fl
		a = clamp01(glow * 0.95)
	}
	col := mix3(cc, vec3f{1, 1, 1}, 0.4*a)
	if beam := t[mud3de.RowStar2][2]; beam > 0 {
		ax, ay := v.pole[0], v.pole[1]
		l := sqrt32(ax*ax + ay*ay)
		if l < 1e-3 {
			ax, ay, l = 0, 1, 1
		}
		ax, ay = ax/l, ay/l
		along := qx*ax + qy*ay
		perp := abs32(qx*ay - qy*ax)
		w := 0.02 * (1 + 0.18*abs32(along))
		b := float32(math.Exp(float64(-perp*perp/(w*w)))) * float32(math.Exp(float64(-abs32(along)*0.28)))
		pf := t[mud3de.RowStar2][3]
		pulse := float32(1)
		if pf > 0 {
			pulse = 0.55 + 0.45*float32(math.Sin(float64(v.Time*pf*6.2831853)))
		}
		b *= pulse * beam
		col = mix3(col, vec3f{0.85, 0.93, 1}, b)
		a = clamp01(max(a, b))
	}
	return Pixel{col[0], col[1], col[2], a, false}
}

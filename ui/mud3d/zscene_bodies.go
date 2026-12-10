// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
)

// The things a viewscreen shows that are not polygons of ships: the sky with its stars, the star itself, a planet, the
// asteroids' rock, and the small pictures that stand for a ship far away (the impostor cache). They draw as the WebGL
// stage draws them (frontend/src/lib/mud3deStageGL.ts), simply and cheaply.

// ---- the sky ----

func (s *ZScene) initStars() {
	const n = 900
	s.starDirs = make([]float32, 4*n)
	st := uint32(12345)
	rnd := func() float64 { st = st*1103515245 + 12345; return float64(st) / 4294967296 }
	for i := range n {
		z := rnd()*2 - 1
		a := rnd() * math.Pi * 2
		r := math.Sqrt(1 - z*z)
		s.starDirs[4*i], s.starDirs[4*i+1], s.starDirs[4*i+2] = float32(r*math.Cos(a)), float32(r*math.Sin(a)), float32(z)
		s.starDirs[4*i+3] = float32(math.Pow(rnd(), 3))
	}
}

var sunLUT struct {
	c    [1025][4]float32 // premultiplied colour and alpha, by d in 0..1
	core float32
}

func zsmooth(e0, e1, x float32) float32 {
	t := max(0, min(1, (x-e0)/(e1-e0)))
	return t * t * (3 - 2*t)
}

// background draws the stars at infinity and the star (a disc with a corona) over the clear colour of the picture.
func (s *ZScene) background(star *ZBody, stars bool) {
	dst := s.dst
	W, H := s.W, s.H
	b := s.basis
	f := float32(H) / 2 / float32(math.Tan(s.cam.FovDeg*math.Pi/360))
	if stars {
		for i := 0; i < len(s.starDirs); i += 4 {
			dx, dy, dz := s.starDirs[i], s.starDirs[i+1], s.starDirs[i+2]
			vz := b[2][0]*dx + b[2][1]*dy + b[2][2]*dz
			if vz <= 0.05 {
				continue
			}
			vx := b[0][0]*dx + b[0][1]*dy + b[0][2]*dz
			vy := b[1][0]*dx + b[1][1]*dy + b[1][2]*dz
			x := int(float32(W)/2 + vx/vz*f)
			y := int(float32(H)/2 - vy/vz*f)
			br := s.starDirs[i+3]
			size := 1
			if br > 0.85 {
				size = 2
			}
			a := 0.25 + 0.7*br
			for yy := y; yy < y+size; yy++ {
				for xx := x; xx < x+size; xx++ {
					if xx < 0 || yy < 0 || xx >= W || yy >= H {
						continue
					}
					p := dst.Pix[yy*dst.Stride+4*xx:]
					p[0] = uint8(min(255, 204*a+float32(p[0])*(1-a)))
					p[1] = uint8(min(255, 224*a+float32(p[1])*(1-a)))
					p[2] = uint8(min(255, 255*a+float32(p[2])*(1-a)))
				}
			}
		}
	}
	if star == nil {
		return
	}
	rx, ry, rz := float32(star.X-s.cam.X), float32(star.Y-s.cam.Y), float32(star.Z-s.cam.Z)
	vz := b[2][0]*rx + b[2][1]*ry + b[2][2]*rz
	if vz <= 0 {
		return
	}
	vx := b[0][0]*rx + b[0][1]*ry + b[0][2]*rz
	vy := b[1][0]*rx + b[1][1]*ry + b[1][2]*rz
	rpx := max(float32(star.RadiusM)*f/vz, 3)
	uR := min(rpx*5, 4000)
	quad := uR * 1.08
	core := min(0.9, rpx/quad)
	cxp, cyp := float32(W)/2+vx/vz*f, float32(H)/2-vy/vz*f
	col := star.Colour
	// the colour of each radius, once
	var lut [1025][4]float32
	for i := range lut {
		d := float32(i) / 1024
		disc := zsmooth(core, core*0.92, d)
		fade := zsmooth(1, 0.55, d)
		var step float32
		if d >= core {
			step = 1
		}
		glow := (float32(math.Exp(float64(-(d-core)*5.5)))*0.9*step + float32(math.Exp(float64(-d*2.2)))*0.25) * fade
		var c [3]float32
		for k := range 3 {
			c[k] = (col[k]*0.35+0.65)*disc + col[k]*glow
		}
		a := max(0, min(1, max(disc, glow)))
		lut[i] = [4]float32{c[0], c[1], c[2], a}
	}
	y0, y1 := max(0, int(cyp-quad)), min(H-1, int(cyp+quad))
	x0, x1 := max(0, int(cxp-quad)), min(W-1, int(cxp+quad))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dx, dy := float32(x)+0.5-cxp, float32(y)+0.5-cyp
			d := float32(math.Sqrt(float64(dx*dx+dy*dy))) / quad
			if d > 1 {
				continue
			}
			l := &lut[int(d*1024)]
			p := dst.Pix[y*dst.Stride+4*x:]
			ia := 1 - l[3]
			p[0] = uint8(min(255, l[0]*255+float32(p[0])*ia))
			p[1] = uint8(min(255, l[1]*255+float32(p[1])*ia))
			p[2] = uint8(min(255, l[2]*255+float32(p[2])*ia))
		}
	}
}

// ---- a planet: an analytic sphere with bands, a lit side and a rim of air ----

type zPlanet struct {
	cx, cy, r float32
	lv        [3]float32 // toward the star, in the camera's axes (x right, y up, z forward)
	col, atmo [3]float32
	bands     float32
	w         float32
	x0, x1    int
	y0, y1    int
	rimScale  float32
}

var noiseTab [64 * 64]float32
var sinTab [4096]float32

func init() {
	h := func(x, y uint32) float32 {
		v := x*374761393 + y*668265263
		v = (v ^ (v >> 13)) * 1274126177
		v ^= v >> 16
		return float32(v&0xffffff) / float32(0x1000000)
	}
	for y := range 64 {
		for x := range 64 {
			noiseTab[y*64+x] = h(uint32(x), uint32(y))
		}
	}
	for i := range sinTab {
		sinTab[i] = float32(math.Sin(float64(i) * 2 * math.Pi / 4096))
	}
}

func zvnoise(x, y float32) float32 {
	fx, fy := float32(math.Floor(float64(x))), float32(math.Floor(float64(y)))
	ix, iy := int(fx)&63, int(fy)&63
	tx, ty := x-fx, y-fy
	tx, ty = tx*tx*(3-2*tx), ty*ty*(3-2*ty)
	a := noiseTab[iy*64+ix]
	b := noiseTab[iy*64+(ix+1)&63]
	c := noiseTab[((iy+1)&63)*64+ix]
	d := noiseTab[((iy+1)&63)*64+(ix+1)&63]
	return (a+(b-a)*tx)*(1-ty) + (c+(d-c)*tx)*ty
}

func fastSin(x float32) float32 {
	i := int(math.Floor(float64(x*(4096/(2*math.Pi))))) & 4095
	return sinTab[i]
}

func (s *ZScene) planetFor(p *ZBody, cam ZCamera) *zPlanet {
	b := s.basis
	rx, ry, rz := float32(p.X-cam.X), float32(p.Y-cam.Y), float32(p.Z-cam.Z)
	vz := b[2][0]*rx + b[2][1]*ry + b[2][2]*rz
	R := float32(p.RadiusM)
	if vz <= R*0.2 {
		return nil
	}
	vx := b[0][0]*rx + b[0][1]*ry + b[0][2]*rz
	vy := b[1][0]*rx + b[1][1]*ry + b[1][2]*rz
	dist := float32(math.Sqrt(float64(rx*rx + ry*ry + rz*rz)))
	rpx := min(R*s.fPx/max(float32(math.Sqrt(float64(max(dist*dist-R*R, 1)))), 1), 6000)
	pl := &zPlanet{r: rpx, col: p.Colour, atmo: p.Atmosphere, bands: p.Bands, rimScale: 0.9}
	if pl.bands == 0 {
		pl.bands = 6
	}
	if pl.atmo == ([3]float32{}) {
		pl.atmo = [3]float32{0.4, 0.6, 1}
	}
	pl.cx = float32(s.RW)/2 + vx/vz*s.fPx
	pl.cy = float32(s.RH)/2 - vy/vz*s.fPx
	L := s.light
	pl.lv = [3]float32{b[0][0]*L[0] + b[0][1]*L[1] + b[0][2]*L[2], b[1][0]*L[0] + b[1][1]*L[1] + b[1][2]*L[2], b[2][0]*L[0] + b[2][1]*L[1] + b[2][2]*L[2]}
	pl.w = 1 / max(vz-R*0.5, 1)
	pl.y0, pl.y1 = int(pl.cy-rpx)-1, int(pl.cy+rpx)+1
	pl.x0, pl.x1 = int(pl.cx-rpx)-1, int(pl.cx+rpx)+1
	if pl.y1 < 0 || pl.y0 >= s.RH || pl.x1 < 0 || pl.x0 >= s.RW {
		return nil
	}
	return pl
}

func (s *ZScene) drawPlanetRows(y0, y1 int) {
	p := s.planet
	W := s.RW
	ya, yb := max(y0, p.y0), min(y1-1, p.y1)
	xa, xb := max(0, p.x0), min(W-1, p.x1)
	if xa > xb {
		return
	}
	inv := 1 / p.r
	for y := ya; y <= yb; y++ {
		qy := -(float32(y) + 0.5 - p.cy) * inv
		for x := xa; x <= xb; x++ {
			qx := (float32(x) + 0.5 - p.cx) * inv
			r2 := qx*qx + qy*qy
			if r2 > 1 {
				continue
			}
			i := y*W + x
			if p.w <= s.zb[i] {
				continue
			}
			nz := float32(math.Sqrt(float64(1 - r2)))
			lat := qy
			band := 0.5 + 0.5*fastSin(lat*p.bands*math.Pi+2*zvnoise(lat*7, qx*2))
			shade := 0.9 + 0.2*zvnoise(qx*9, qy*9)
			nl := qx*p.lv[0] + qy*p.lv[1] - nz*p.lv[2]
			lit := max(0, min(1, nl*1.1+0.08))
			rim := (1 - nz) * (1 - nz) * (1 - nz) * max(0, min(1, nl+0.45)) * p.rimScale
			var c [3]uint32
			for k := range 3 {
				base := (p.col[k]*0.62 + (p.col[k]*1.1-p.col[k]*0.62)*band) * shade
				v := (base*(0.07+0.93*lit) + p.atmo[k]*rim) * 255
				c[k] = uint32(max(0, min(255, v+0.5)))
			}
			s.zb[i] = p.w
			s.key[i] = -2
			s.col[i] = 0xff000000 | c[2]<<16 | c[1]<<8 | c[0]
		}
		if int32(xa) < s.rmin[y] {
			s.rmin[y] = int32(xa)
		}
		if int32(xb) > s.rmax[y] {
			s.rmax[y] = int32(xb)
		}
		s.mark(y, xa, xb)
	}
}

// ---- a dot: an object smaller than about 12 px ----

func (s *ZScene) drawDot(in *zInst, y0, y1 int) {
	r := in.rpx
	W := s.RW
	core := s.tabs[int(in.row)*17+12] // as the WebGL stage: a lit centre, and the middle band round it
	rim := s.tabs[int(in.row)*17+8]
	ya, yb := max(y0, int(in.sy-r)), min(y1-1, int(in.sy+r))
	xa, xb := max(0, int(in.sx-r)), min(W-1, int(in.sx+r))
	rr := r * r
	for y := ya; y <= yb; y++ {
		dy := float32(y) + 0.5 - in.sy
		drawn := false
		for x := xa; x <= xb; x++ {
			dx := float32(x) + 0.5 - in.sx
			d2 := dx*dx + dy*dy
			if d2 > rr {
				continue
			}
			i := y*W + x
			if in.w <= s.zb[i] {
				continue
			}
			colour := rim
			if d2 < 0.35*rr {
				colour = core
			}
			s.zb[i], s.key[i], s.col[i] = in.w, -2, colour
			drawn = true
		}
		if drawn {
			if int32(xa) < s.rmin[y] {
				s.rmin[y] = int32(xa)
			}
			if int32(xb) > s.rmax[y] {
				s.rmax[y] = int32(xb)
			}
			s.mark(y, xa, xb)
		}
	}
}

// ---- the impostor cache ----

type impKey struct {
	model, pal uint16
	hurt       uint32
	qa, qe, n  int8
}

type zImp struct {
	n   int
	pix []uint32 // n x n, 0 where nothing is drawn
}

const impAzSteps = 16

// addImpostor makes the instance a blit of a cached picture of its model; false if the model has no level to draw.
func (s *ZScene) addImpostor(in *zInst, sm *ZSceneModel, pal int, px float32, rx, ry, rz float32, cx, cy, cz [3]float32) bool {
	n := 64
	lvl := 1
	if px > 64 {
		n, lvl = 128, 2
	}
	cl := in.camL
	l := float32(math.Sqrt(float64(cl[0]*cl[0] + cl[1]*cl[1] + cl[2]*cl[2])))
	if l == 0 {
		return false
	}
	az := math.Atan2(float64(cl[1]), float64(cl[0]))
	el := math.Asin(float64(max(-1, min(1, cl[2]/l))))
	qa := int(math.Round(az/(2*math.Pi/impAzSteps))) & (impAzSteps - 1)
	qe := max(-2, min(2, int(math.Round(el/(math.Pi/4)))))
	hurt := in.hurt
	key := impKey{model: uint16(sm.idx), pal: uint16(pal), hurt: hurt, qa: int8(qa), qe: int8(qe), n: int8(n / 64)}
	imp := s.imp[key]
	if imp == nil {
		s.statsLive.ImpMisses++
		if len(s.imp) > 1500 {
			clear(s.imp)
		}
		m := sm.Levels[lvl]
		rend := s.impRend[m]
		if rend == nil {
			rend = NewZRenderer(m)
			s.impRend[m] = rend
		}
		var dmg []string
		for z := 0; z < len(m.Zones) && z < 32; z++ {
			if hurt>>z&1 != 0 {
				dmg = append(dmg, m.Zones[z])
			}
		}
		img := rend.Render(ZOptions{W: n, H: n, Az: float64(qa) * 360 / impAzSteps, El: float64(qe) * 45, Palette: sm.Pal[pal], Damage: dmg, Outline: OutlineLight, AA: true, NoFit: true, Workers: 1})
		imp = &zImp{n: n, pix: make([]uint32, n*n)}
		for i := 0; i < n*n; i++ {
			p := img.Pix[4*i:]
			if p[3] >= 128 {
				imp.pix[i] = 0xff000000 | uint32(p[2])<<16 | uint32(p[1])<<8 | uint32(p[0])
			}
		}
		s.imp[key] = imp
	} else {
		s.statsLive.ImpHits++
	}
	in.kind = instImp
	in.imp = imp
	in.k = 0.92 * float32(n) / px
	in.rpx = float32(n) / (2 * in.k)
	s.addBlit(in)
	return true
}

func (s *ZScene) drawImp(in *zInst, y0, y1 int) {
	imp := in.imp
	n := imp.n
	W := s.RW
	r := in.rpx
	k := in.k
	ya, yb := max(y0, int(in.sy-r)-1), min(y1-1, int(in.sy+r)+1)
	xa, xb := max(0, int(in.sx-r)-1), min(W-1, int(in.sx+r)+1)
	half := float32(n) / 2
	for y := ya; y <= yb; y++ {
		iy := int(half + (float32(y)+0.5-in.sy)*k)
		if iy < 0 || iy >= n {
			continue
		}
		row := imp.pix[iy*n : iy*n+n]
		drawn := false
		for x := xa; x <= xb; x++ {
			ix := int(half + (float32(x)+0.5-in.sx)*k)
			if ix < 0 || ix >= n {
				continue
			}
			c := row[ix]
			if c == 0 {
				continue
			}
			i := y*W + x
			if in.w <= s.zb[i] {
				continue
			}
			s.zb[i], s.key[i], s.col[i] = in.w, -2, c
			drawn = true
		}
		if drawn {
			if int32(xa) < s.rmin[y] {
				s.rmin[y] = int32(xa)
			}
			if int32(xb) > s.rmax[y] {
				s.rmax[y] = int32(xb)
			}
			s.mark(y, xa, xb)
		}
	}
}

// ---- the rock of an asteroid field ----

// RockZModel is a small rough icosahedron with flat faces, as the WebGL stage's rock.
func RockZModel(seed uint32) *ZModel {
	t := (1 + math.Sqrt(5)) / 2
	base := [12][3]float64{{-1, t, 0}, {1, t, 0}, {-1, -t, 0}, {1, -t, 0}, {0, -1, t}, {0, 1, t}, {0, -1, -t}, {0, 1, -t}, {t, 0, -1}, {t, 0, 1}, {-t, 0, -1}, {-t, 0, 1}}
	tri := [20][3]int{{0, 11, 5}, {0, 5, 1}, {0, 1, 7}, {0, 7, 10}, {0, 10, 11}, {1, 5, 9}, {5, 11, 4}, {11, 10, 2}, {10, 7, 6}, {7, 1, 8}, {3, 9, 4}, {3, 4, 2}, {3, 2, 6}, {3, 6, 8}, {3, 8, 9}, {4, 9, 5}, {2, 4, 11}, {6, 2, 10}, {8, 6, 7}, {9, 8, 1}}
	st := seed
	rnd := func() float64 {
		st += 0x6d2b79f5
		x := st
		x = (x ^ (x >> 15)) * (x | 1)
		x ^= x + (x^(x>>7))*(x|61)
		return float64(x^(x>>14)) / 4294967296
	}
	m := &ZModel{Name: "rock", Title: "Rock", Radius: 1, SizeM: 100, Zones: []string{"rock"}, Palettes: nil, slotName: []string{"rock"}}
	for _, v := range base {
		l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
		r := 0.7 + 0.45*rnd()
		m.vx = append(m.vx, float32(v[0]/l*r))
		m.vy = append(m.vy, float32(v[1]/l*r*0.85))
		m.vz = append(m.vz, float32(v[2]/l*r))
	}
	cos46 := float32(math.Cos(46 * math.Pi / 180))
	for i, f := range tri {
		a, b, c := f[0], f[1], f[2]
		e1 := [3]float32{m.vx[b] - m.vx[a], m.vy[b] - m.vy[a], m.vz[b] - m.vz[a]}
		e2 := [3]float32{m.vx[c] - m.vx[a], m.vy[c] - m.vy[a], m.vz[c] - m.vz[a]}
		n := [3]float32{e1[1]*e2[2] - e1[2]*e2[1], e1[2]*e2[0] - e1[0]*e2[2], e1[0]*e2[1] - e1[1]*e2[0]}
		cx, cy, cz := (m.vx[a]+m.vx[b]+m.vx[c])/3, (m.vy[a]+m.vy[b]+m.vy[c])/3, (m.vz[a]+m.vz[b]+m.vz[c])/3
		if n[0]*cx+n[1]*cy+n[2]*cz < 0 {
			n = [3]float32{-n[0], -n[1], -n[2]}
		}
		l := float32(math.Sqrt(float64(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])))
		n = [3]float32{n[0] / l, n[1] / l, n[2] / l}
		m.face = append(m.face, zface{n: n, part: 0, grp: 0, slot: 0, cos: cos46})
		first := int32(len(m.cv))
		m.cv = append(m.cv, int32(a), int32(b), int32(c))
		m.tri = append(m.tri, first, first+1, first+2)
		m.triFace = append(m.triFace, int32(i))
	}
	m.partZone = []int32{0}
	m.Faces, m.Triangles = len(m.face), len(m.triFace)
	m.rampsFor = func(string) ([]ramp, map[string]rgb) {
		return []ramp{{c: [3]rgb{{178, 154, 134}, {113, 98, 86}, {48, 42, 38}}, rim: rgb{20, 16, 14}}}, nil
	}
	return m
}

// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"image/color"
	"math"

	"github.com/waypointmu/gmcpkg/mud3de"
)

// A body's ground can come from its recipe (worked out per pixel from noise) or from maps painted on it: equirectangular
// pictures wrapped on the sphere. The maps are baked from the recipe by BakeBody (so the recipe stays the source) or painted
// by an artist; the renderers read them the same way (the WebGL shader samples them as textures, this file in software).
//
//	albedo  RGB   the colour of the surface in no light (a star: a grey brightness multiplier)
//	clouds  grey  the cloud density, 0 to 1 (a planet's own clouds; they drift)
//	lights  RGB   light the surface gives itself: city lights (shown on the night side only) or lava (always)
//	height  grey  the height from 0 to 1: the sea is where it is below the recipe's sea level; the relief shading comes from it

// texMap is one map with its mip chain.
type texMap struct {
	w, h, ch int
	lv       [][]uint8
	lw, lh   []int
}

func newTexMap(img image.Image, gray bool) *texMap {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ch := 3
	if gray {
		ch = 1
	}
	pix := make([]uint8, w*h*ch)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA64Model.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA64)
			i := (y*w + x) * ch
			if gray {
				pix[i] = uint8(c.R >> 8)
			} else {
				pix[i], pix[i+1], pix[i+2] = uint8(c.R>>8), uint8(c.G>>8), uint8(c.B>>8)
			}
		}
	}
	m := &texMap{w: w, h: h, ch: ch, lv: [][]uint8{pix}, lw: []int{w}, lh: []int{h}}
	for w > 2 && h > 1 {
		nw, nh := w/2, max(1, h/2)
		src, dst := m.lv[len(m.lv)-1], make([]uint8, nw*nh*ch)
		for y := 0; y < nh; y++ {
			for x := 0; x < nw; x++ {
				for c := 0; c < ch; c++ {
					a := int(src[((min(2*y, h-1))*w+2*x)*ch+c]) + int(src[((min(2*y, h-1))*w+2*x+1)*ch+c]) +
						int(src[((min(2*y+1, h-1))*w+2*x)*ch+c]) + int(src[((min(2*y+1, h-1))*w+2*x+1)*ch+c])
					dst[(y*nw+x)*ch+c] = uint8((a + 2) / 4)
				}
			}
		}
		m.lv, m.lw, m.lh = append(m.lv, dst), append(m.lw, nw), append(m.lh, nh)
		w, h = nw, nh
	}
	return m
}

// sample reads the map at (u, v) (u wraps round the equator, v 0 at the south pole to 1 at the north), bilinear, at a mip
// level (0 the full size).
func (m *texMap) sample(u, v float32, lod int) [3]float32 {
	lod = min(max(lod, 0), len(m.lv)-1)
	w, h := m.lw[lod], m.lh[lod]
	pix := m.lv[lod]
	x := (u-ffloor(u))*float32(w) - 0.5
	y := (1-v)*float32(h) - 0.5
	x0, y0 := ffloor(x), ffloor(y)
	fx, fy := x-x0, y-y0
	ix0 := (int(x0)%w + w) % w
	ix1 := (ix0 + 1) % w
	iy0 := min(max(int(y0), 0), h-1)
	iy1 := min(max(int(y0)+1, 0), h-1)
	var out [3]float32
	for c := 0; c < m.ch; c++ {
		a := float32(pix[(iy0*w+ix0)*m.ch+c])
		b := float32(pix[(iy0*w+ix1)*m.ch+c])
		cc := float32(pix[(iy1*w+ix0)*m.ch+c])
		d := float32(pix[(iy1*w+ix1)*m.ch+c])
		out[c] = (a*(1-fx)*(1-fy) + b*fx*(1-fy) + cc*(1-fx)*fy + d*fx*fy) / 255
	}
	if m.ch == 1 {
		out[1], out[2] = out[0], out[0]
	}
	return out
}

// BodyMaps are the painted maps of a body, ready to be read. Any of them may be nil.
type BodyMaps struct {
	Albedo, Lights, Clouds, Height *texMap
}

// NewBodyMaps prepares maps (any may be nil) for reading.
func NewBodyMaps(albedo, clouds, lights, height image.Image) *BodyMaps {
	m := &BodyMaps{}
	if albedo != nil {
		m.Albedo = newTexMap(albedo, false)
	}
	if clouds != nil {
		m.Clouds = newTexMap(clouds, true)
	}
	if lights != nil {
		m.Lights = newTexMap(lights, false)
	}
	if height != nil {
		m.Height = newTexMap(height, true)
	}
	return m
}

func sphereUV(p vec3f) (u, v float32) {
	u = float32(math.Atan2(float64(p[1]), float64(p[0])))/(2*math.Pi) + 0.5
	v = float32(math.Asin(float64(max(-1, min(1, p[2])))))/math.Pi + 0.5
	return
}

func (v *BodyView) lodFor(m *texMap) int {
	if m == nil || v.pxR <= 0 {
		return 0
	}
	t := float32(m.w) / (2 * math.Pi) / v.pxR // texels across one pixel at the middle of the disc
	if t <= 1 {
		return 0
	}
	return int(math.Log2(float64(t)) + 0.5)
}

// surf is what the surface looks like at a point before any light falls on it.
type surf struct {
	col   vec3f   // colour
	emis  vec3f   // light the surface gives itself (lava, or the city lights, which the night side only shows)
	h     float32 // height 0 to 1 (a gas giant has none)
	water bool
	land  float32 // 1 on land, 0 on water, ice and lava (where no city is)
}

// surface is the ground at a point p of the sphere (a unit vector in the body's own axes).
func (v *BodyView) surface(p vec3f) surf {
	if v.Maps != nil && v.Maps.Albedo != nil {
		return v.texSurface(p)
	}
	return v.procSurface(p)
}

func (v *BodyView) texSurface(p vec3f) surf {
	t := v.T
	m := v.Maps
	u, vv := sphereUV(p)
	s := surf{land: 1}
	a := m.Albedo.sample(u, vv, v.lodFor(m.Albedo))
	s.col = vec3f{a[0], a[1], a[2]}
	if m.Height != nil {
		s.h = m.Height.sample(u, vv, v.lodFor(m.Height))[0]
		if sea := t[mud3de.RowTerrain2][1]; sea >= 0 && s.h < sea {
			s.water, s.land = true, 0
		}
	}
	if m.Lights != nil {
		l := m.Lights.sample(u, vv, v.lodFor(m.Lights))
		s.emis = vec3f{l[0] * l[0] * 4, l[1] * l[1] * 4, l[2] * l[2] * 4}
	}
	if t[mud3de.RowLava][3] > 0 || t[mud3de.RowBands][2] > 0 {
		s.land = 0
	}
	return s
}

// procSurface works the surface out from the recipe.
func (v *BodyView) procSurface(p vec3f) surf {
	t := v.T
	if t[mud3de.RowBands][2] > 0 {
		return surf{col: v.gasGiant(p)}
	}
	oct := v.octs(t[mud3de.RowTerrain][1])
	h := v.terrainBase(p, oct)
	var cr float32
	if t[mud3de.RowCrater][3] > 0 {
		cr = v.craters(p)
		h += cr
	}
	sea := t[mud3de.RowTerrain2][1]
	s := surf{h: h, land: 1}
	var hn float32
	if sea >= 0 {
		hn = clamp01((h - sea) / max(1-sea, 0.01))
	} else {
		hn = h
	}
	if sea >= 0 && h < sea {
		s.water, s.land = true, 0
		d := (sea - h) / max(sea, 0.01)
		s.col = mix3(rowRGB(t, mud3de.RowWaterSh), rowRGB(t, mud3de.RowWaterDp), bstep(0, 0.6, d))
	} else {
		o := seedOff(v.seed, 41)
		mo := 0.5 + 0.5*fbm(p[0]*t[mud3de.RowTerrain2][3]+o[0], p[1]*t[mud3de.RowTerrain2][3]+o[1], p[2]*t[mud3de.RowTerrain2][3]+o[2], v.seed+5, 3, 0.5)
		s.col = mix3(bramp(t, mud3de.RowLandB, hn), bramp(t, mud3de.RowLandA, hn), clamp01(mo*1.4-0.2))
	}
	if t[mud3de.RowCrater][3] > 0 && !s.water {
		// bright rims and ejecta, dark floors, and a fine grain of dust
		og := seedOff(v.seed, 97)
		grain := fbm(p[0]*70+og[0], p[1]*70+og[1], p[2]*70+og[2], v.seed+91, 3, 0.55)
		s.col = s.col.scale(max(0.35, 1+max(min(cr*5, 0.7), -0.45)+0.07*grain))
	}
	if t[mud3de.RowLava][3] > 0 {
		crack, warm := v.tectonic(p)
		o := seedOff(v.seed, 55)
		fl := 0.55 + 0.9*(0.5+0.5*fbm(p[0]*16+o[0], p[1]*16+o[1], p[2]*16+o[2], v.seed+13, 3, 0.5))
		hot := crack*fl + warm*0.14
		s.emis = rowRGB(t, mud3de.RowLavaCol).scale(t[mud3de.RowLava][1] * hot)
		// the crust between the cracks is mottled, and darker where it is hot
		mot := 0.78 + 0.44*(0.5+0.5*fbm(p[0]*9+o[2], p[1]*9+o[0], p[2]*9+o[1], v.seed+14, 4, 0.5))
		s.col = s.col.scale(mot * (1 - 0.8*crack*t[mud3de.RowLavaCol][3] - 0.3*warm*t[mud3de.RowLavaCol][3]))
		s.h = clamp01(s.h - 0.12*crack)
		s.water, s.land = false, 0
	}
	if t[mud3de.RowIce][3] > 0 {
		o := seedOff(v.seed, 61)
		wob := 0.5 + 0.5*gnoise(p[0]*8+o[0], p[1]*8+o[1], p[2]*8+o[2], v.seed+17)
		ss := abs32(p[2]) + (wob-0.5)*t[mud3de.RowIce][2]*0.5
		ice := bstep(t[mud3de.RowIce][0]-t[mud3de.RowIce][1], t[mud3de.RowIce][0]+t[mud3de.RowIce][1], ss)
		s.col = mix3(s.col, vec3f{0.93, 0.96, 0.99}, ice)
		if ice > 0.3 {
			s.water, s.land = false, 0
		}
	}
	if d := t[mud3de.RowLights][3]; d > 0 && s.land > 0 {
		o := seedOff(v.seed, 33)
		big := bstep(0.42, 0.7, 0.5+0.5*gnoise(p[0]*5+o[0], p[1]*5+o[1], p[2]*5+o[2], v.seed+11))
		f := fbm(p[0]*24+o[1], p[1]*24+o[2], p[2]*24+o[0], v.seed+12, 2, 0.5)
		sparkle := bstep(0.55-d*0.2, 0.85, 0.5+0.5*f)
		s.emis = rowRGB(t, mud3de.RowLights).scale(big * sparkle * d * 2.4)
	}
	return s
}

// relief is the factor the ground's slope toward the light gives its brightness (1 on flat ground).
func (v *BodyView) relief(p vec3f, h float32) float32 {
	t := v.T
	rel := t[mud3de.RowTerrain2][2]
	if rel <= 0 {
		return 1
	}
	Ll := v.local(v.L)
	tl := Ll.add(p.scale(-Ll.dot(p)))
	if tl.dot(tl) < 1e-6 {
		return 1
	}
	tl = norm3(tl)
	const eps = 0.02
	q := norm3(p.add(tl.scale(eps)))
	var h2 float32
	if v.Maps != nil && v.Maps.Height != nil {
		u, vv := sphereUV(q)
		h2 = v.Maps.Height.sample(u, vv, v.lodFor(v.Maps.Height))[0]
	} else {
		h2 = v.terrain(q, min(v.octs(t[mud3de.RowTerrain][1]), 4))
	}
	slope := (h2 - h) / eps
	return max(0.5, min(1.5, 1+rel*0.06*slope))
}

// cloudsAt is the cloud cover from 0 to 1 at a point (with the drift of the clouds in time).
func (v *BodyView) cloudsAt(p vec3f) float32 {
	t := v.T
	th := 1 - t[mud3de.RowClouds][0]
	if v.Maps != nil && v.Maps.Clouds != nil {
		u, vv := sphereUV(p)
		u += v.Time * t[mud3de.RowClouds2][0]
		return v.Maps.Clouds.sample(u, vv, v.lodFor(v.Maps.Clouds))[0]
	}
	return bstep(th-0.07, th+0.13, v.cloudValue(p))
}

// ---- baking ----

// BakeOptions say what to bake and how big.
type BakeOptions struct {
	W, H int // the size of each map; H is W/2 for an equirectangular map
}

// BakedMaps are the maps of a body, as pictures.
type BakedMaps struct {
	Albedo, Lights *image.NRGBA
	Clouds, Height *image.Gray
}

// BakeBody works a recipe out into maps. The 3D noise is sampled on the sphere itself (never in latitude and longitude), so
// the maps have no pinching at the poles and no seam.
func BakeBody(b *mud3de.Body, o BakeOptions) *BakedMaps {
	W, H := o.W, o.H
	if W == 0 {
		W = 1024
	}
	if H == 0 {
		H = W / 2
	}
	v := NewBodyView(b, [3]float32{0, 0, 1}, 0, 0, 0)
	v.Maps = nil
	t := v.T
	out := &BakedMaps{Albedo: image.NewNRGBA(image.Rect(0, 0, W, H))}
	hasLights := t[mud3de.RowLights][3] > 0 || t[mud3de.RowLava][3] > 0
	hasClouds := t[mud3de.RowClouds2][2] > 0
	hasHeight := t[mud3de.RowBands][2] == 0 && !b.Star
	if hasLights {
		out.Lights = image.NewNRGBA(image.Rect(0, 0, W, H))
	}
	if hasClouds {
		out.Clouds = image.NewGray(image.Rect(0, 0, W, H))
	}
	if hasHeight {
		out.Height = image.NewGray(image.Rect(0, 0, W, H))
	}
	to8 := func(x float32) uint8 { return uint8(clamp01(x)*255 + 0.5) }
	rows := make(chan int, H)
	for y := 0; y < H; y++ {
		rows <- y
	}
	close(rows)
	done := make(chan struct{})
	workers := 8
	for w := 0; w < workers; w++ {
		go func() {
			for y := range rows {
				lat := (0.5 - (float32(y)+0.5)/float32(H)) * math.Pi
				cl, sl := float32(math.Cos(float64(lat))), float32(math.Sin(float64(lat)))
				for x := 0; x < W; x++ {
					lon := ((float32(x)+0.5)/float32(W) - 0.5) * 2 * math.Pi
					p := vec3f{cl * float32(math.Cos(float64(lon))), cl * float32(math.Sin(float64(lon))), sl}
					if b.Star {
						bv := v.starBase(p)
						g := to8(bv / 1.6)
						out.Albedo.SetNRGBA(x, y, color.NRGBA{g, g, g, 255})
						continue
					}
					s := v.procSurface(p)
					out.Albedo.SetNRGBA(x, y, color.NRGBA{to8(s.col[0]), to8(s.col[1]), to8(s.col[2]), 255})
					if out.Lights != nil {
						out.Lights.SetNRGBA(x, y, color.NRGBA{to8(sqrt32(s.emis[0] / 4)), to8(sqrt32(s.emis[1] / 4)), to8(sqrt32(s.emis[2] / 4)), 255})
					}
					if out.Height != nil {
						out.Height.SetGray(x, y, color.Gray{to8(s.h)})
					}
					if out.Clouds != nil {
						out.Clouds.SetGray(x, y, color.Gray{to8(bstep(1-t[mud3de.RowClouds][0]-0.07, 1-t[mud3de.RowClouds][0]+0.13, v.cloudValue(p)))})
					}
				}
			}
			done <- struct{}{}
		}()
	}
	for w := 0; w < workers; w++ {
		<-done
	}
	return out
}

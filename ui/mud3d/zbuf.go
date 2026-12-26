// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"
)

// The depth-buffer renderer. Every polygon is filled in any order: each pixel keeps the nearest surface, so there is
// no draw order to work out, no face to cut and no hidden face to remove. Each pixel is shaded from the normal
// there (interpolated from the corners for a smooth surface) in bands of the colour slot's ramp. Outlines are found
// afterwards from the picture itself: a band round every shape that has something farther behind it, and thin lines
// where two parts meet or a surface turns a corner. A depth buffer is one pass over the polygons, so a model of a few
// thousand polygons draws in a few milliseconds, and the same code runs headless, in tests and for terminals.

// ZOptions is one drawing.
type ZOptions struct {
	W, H    int
	Az, El  float64 // degrees: 0, 0 sees the model from ahead, 90, 0 from starboard, 0, 90 from above
	Zoom    float64 // 1 fits the model in the frame; 0 means 1
	Palette string  // a faction, "" for the model's own
	Damage  []string
	Outline ZOutline
	Creases bool    // thin lines where two parts meet or a surface turns a corner
	Flat    bool    // shade each polygon flat: face normals, no smoothing
	AA      bool    // soften the edges: only pixels at an edge are blended, so it costs a fraction of a drawing
	Super   bool    // draw at twice the size and average (the slow, exact way to antialias)
	NoFit   bool    // keep the origin centred at the usual scale, whatever leaves the frame (scene impostors)
	Extent  float64 // depth pictures only: half the frame in model units, scale W/(2*Extent) per axis, origin centred (implies NoFit)
	Workers int     // rows are shared among this many goroutines; 0 picks by the machine, 1 is one
}

// ZOutline is the colour of the band round shapes.
type ZOutline uint8

const (
	OutlineLight ZOutline = iota // the slot's light line colour, as the painter draws
	OutlineDark                  // a dark shade of the slot
	OutlineOff
)

// ZStats says where the time of the last drawing went.
type ZStats struct {
	Setup, Fill, Outline, Resolve time.Duration
	Triangles, Drawn              int // polygons' triangles, and those that passed the back-face test
	Width, Height                 int // of the buffers (twice the picture with AA)
}

// Total is the whole drawing.
func (s ZStats) Total() time.Duration { return s.Setup + s.Fill + s.Outline + s.Resolve }

// ZRenderer draws one ZModel again and again, keeping its buffers between pictures. It is not safe for two pictures
// at once; make one per goroutine.
type ZRenderer struct {
	m *ZModel

	fr         zframing // of the last drawing
	zb         []float32
	fid        []int32
	col        []uint32
	stampZ     []float32
	stampC     []uint32
	edge       []uint8
	edgePix    [][]int32
	sx, sy, sz []float32
	ftab       []int32 // table of each face for this picture
	tabs       [][17]uint32
	rim        []uint32 // per table: the outline colour
	crs        []uint32 // per table: the crease colour
	w, h       int
	box        image.Rectangle // what was drawn, in buffer pixels
	Stats      ZStats
}

// NewZRenderer makes a renderer for a model.
func NewZRenderer(m *ZModel) *ZRenderer { return &ZRenderer{m: m} }

func clamp8(v float32) uint32 { return uint32(max(0, min(255, v+0.5))) }

func packRGB(c rgb) uint32 { return 0xff000000 | clamp8(c[2])<<16 | clamp8(c[1])<<8 | clamp8(c[0]) }

func mixRGB(a, b rgb, k float32) rgb {
	return rgb{a[0] + (b[0]-a[0])*k, a[1] + (b[1]-a[1])*k, a[2] + (b[2]-a[2])*k}
}

func rampPoint(r *ramp, t float32) rgb {
	a, b, k := r.c[2], r.c[1], t*2
	if t >= 0.5 {
		a, b, k = r.c[1], r.c[0], (t-0.5)*2
	}
	return mixRGB(a, b, k)
}

func (r *ZRenderer) ensure(w, h int) {
	if r.w == w && r.h == h {
		return
	}
	r.w, r.h = w, h
	n := w * h
	r.zb, r.fid, r.col = make([]float32, n), make([]int32, n), make([]uint32, n)
	r.stampZ, r.stampC = make([]float32, n), make([]uint32, n)
	r.edge = make([]uint8, n)
	nv := len(r.m.vx)
	r.sx, r.sy, r.sz = make([]float32, nv), make([]float32, nv), make([]float32, nv)
}

// buildTables makes, for each slot with and without damage, the colour of each of the 17 bands of light, the colour of
// the outline round it and the colour of its crease lines. Table 2*slot is the slot as it is, 2*slot+1 damaged.
func (m *ZModel) buildTables(o ZOptions) (tabs [][17]uint32, rims, crs []uint32) {
	pal := m.palette(o.Palette)
	n := 2 * len(pal.ramps)
	tabs, rims, crs = make([][17]uint32, n), make([]uint32, n), make([]uint32, n)
	for s := range pal.ramps {
		rp := &pal.ramps[s]
		for hurt := range 2 {
			i := 2*s + hurt
			for step := 0; step <= 16; step++ {
				t := max(0, min(1, 0.5+float32(step-8)/16))
				c := rampPoint(rp, t)
				if hurt == 1 {
					c = mixRGB(c, rampPoint(&ramp{c: damageRamp}, t), 0.82)
				}
				tabs[i][step] = packRGB(c)
			}
			rim := rp.rim
			switch {
			case hurt == 1:
				rim = rgb{255, 200, 184}
			case o.Outline == OutlineDark:
				d := rp.c[2]
				rim = rgb{d[0] * 0.4, d[1] * 0.4, d[2] * 0.4}
			}
			rims[i] = packRGB(rim)
			d := rp.c[2]
			crs[i] = packRGB(rgb{d[0] * 0.55, d[1] * 0.55, d[2] * 0.55})
		}
	}
	return tabs, rims, crs
}

// tables makes the colour tables of a drawing and the table of each face.
func (r *ZRenderer) tables(o ZOptions) {
	m := r.m
	r.tabs, r.rim, r.crs = m.buildTables(o)
	if len(r.ftab) != len(m.face) {
		r.ftab = make([]int32, len(m.face))
	}
	hurt := make([]bool, len(m.Zones))
	for _, z := range o.Damage {
		if i, ok := slices.BinarySearch(m.Zones, z); ok {
			hurt[i] = true
		}
	}
	for i, f := range m.face {
		t := 2 * f.slot
		if hurt[m.partZone[f.part]] {
			t++
		}
		r.ftab[i] = t
	}
}

// Render draws the model and returns the picture: transparent where nothing is drawn.
func (r *ZRenderer) Render(o ZOptions) *image.NRGBA {
	t0 := time.Now()
	m := r.m
	ss := 1
	if o.Super {
		ss = 2
	}
	W, H := max(1, o.W)*ss, max(1, o.H)*ss
	r.ensure(W, H)
	r.tables(o)
	for i := range r.zb {
		r.zb[i], r.fid[i], r.col[i] = -1e30, -1, 0
	}
	a, e := o.Az*math.Pi/180, o.El*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	right := [3]float32{float32(sa), float32(-ca), 0}
	up := [3]float32{float32(-se * ca), float32(-se * sa), float32(ce)}
	dir := [3]float32{float32(ce * ca), float32(ce * sa), float32(se)}
	var light [3]float32
	var ll float32
	for i := range light {
		light[i] = -0.42*right[i] + 0.6*up[i] + 0.68*dir[i]
		ll += light[i] * light[i]
	}
	ll = float32(math.Sqrt(float64(ll)))
	for i := range light {
		light[i] /= ll
	}
	fr := r.frame(o, W, H, right, up)
	r.fr = fr
	s, cx, cy := fr.s, fr.cx, fr.cy
	for i := range m.vx {
		x, y, z := m.vx[i], m.vy[i], m.vz[i]
		r.sx[i] = cx + s*(right[0]*x+right[1]*y+right[2]*z)
		r.sy[i] = cy - s*(up[0]*x+up[1]*y+up[2]*z)
		r.sz[i] = dir[0]*x + dir[1]*y + dir[2]*z // bigger is nearer
	}
	r.Stats = ZStats{Triangles: len(m.triFace), Width: W, Height: H}
	r.Stats.Setup = time.Since(t0)

	t1 := time.Now()
	workers := o.Workers
	if workers <= 0 {
		workers = min(runtime.NumCPU(), 8)
	}
	workers = max(1, min(workers, 16))
	if workers == 1 || H < 64 {
		r.fill(0, H, dir, light, o.Flat)
	} else {
		var wg sync.WaitGroup
		for k := range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r.fill(H*k/workers, H*(k+1)/workers, dir, light, o.Flat)
			}()
		}
		wg.Wait()
	}
	// the drawn box is every pixel with a surface
	r.box = image.Rect(W, H, 0, 0)
	r.Stats.Fill = time.Since(t1)
	r.findBox()

	t2 := time.Now()
	clear(r.edge)
	if o.Outline != OutlineOff {
		r.outline(s, ss, workers)
	}
	if o.Creases {
		r.creases(s)
	}
	if o.AA && ss == 1 {
		r.softenEdges()
	}
	r.Stats.Outline = time.Since(t2)

	t3 := time.Now()
	img := r.resolve(o, ss)
	r.glows(img, o, ss, right, up, dir, s, cx, cy)
	r.Stats.Resolve = time.Since(t3)
	return img
}

func (r *ZRenderer) findBox() {
	W, H := r.w, r.h
	x0, y0, x1, y1 := W, H, -1, -1
	for y := 0; y < H; y++ {
		row := r.fid[y*W : (y+1)*W]
		for x, f := range row {
			if f >= 0 {
				if x < x0 {
					x0 = x
				}
				if x > x1 {
					x1 = x
				}
				if y < y0 {
					y0 = y
				}
				y1 = y
			}
		}
	}
	if x1 < 0 {
		r.box = image.Rectangle{}
		return
	}
	r.box = image.Rect(x0, y0, x1+1, y1+1)
}

// fill rasterises the triangles into rows y0 to y1 (exclusive) of the buffers.
func (r *ZRenderer) fill(y0, y1 int, dir, light [3]float32, flat bool) {
	m := r.m
	W := r.w
	zb, fid, col := r.zb, r.fid, r.col
	drawn := 0
	smooth := m.cn != nil && !flat
	for t := 0; t < len(m.tri); t += 3 {
		f := m.triFace[t/3]
		fn := m.face[f].n
		if fn[0]*dir[0]+fn[1]*dir[1]+fn[2]*dir[2] <= 0.0005 {
			continue
		}
		c0, c1, c2 := m.tri[t], m.tri[t+1], m.tri[t+2]
		v0, v1, v2 := m.cv[c0], m.cv[c1], m.cv[c2]
		x0, ya, x1, yb, x2, yc := r.sx[v0], r.sy[v0], r.sx[v1], r.sy[v1], r.sx[v2], r.sy[v2]
		area := (x1-x0)*(yc-ya) - (x2-x0)*(yb-ya)
		if area > -1e-6 && area < 1e-6 {
			continue
		}
		minx := int(math.Floor(float64(min(x0, x1, x2))))
		maxx := int(math.Ceil(float64(max(x0, x1, x2))))
		miny := int(math.Floor(float64(min(ya, yb, yc))))
		maxy := int(math.Ceil(float64(max(ya, yb, yc))))
		minx, miny = max(minx, 0), max(miny, y0)
		maxx, maxy = min(maxx, W-1), min(maxy, y1-1)
		if minx > maxx || miny > maxy {
			continue
		}
		drawn++
		inv := 1 / area
		z0, z1, z2 := r.sz[v0], r.sz[v1], r.sz[v2]
		var n0, n1, n2 [3]float32
		if smooth {
			n0 = [3]float32{m.cn[3*c0], m.cn[3*c0+1], m.cn[3*c0+2]}
			n1 = [3]float32{m.cn[3*c1], m.cn[3*c1+1], m.cn[3*c1+2]}
			n2 = [3]float32{m.cn[3*c2], m.cn[3*c2+1], m.cn[3*c2+2]}
		} else {
			n0, n1, n2 = fn, fn, fn
		}
		tab := &r.tabs[r.ftab[f]]
		// barycentric weights as affine functions of the pixel centre: w_k = A_k*px + B_k*py + C_k
		A0, B0 := -(yc-yb)*inv, (x2-x1)*inv
		C0 := (-(x2-x1)*yb + (yc-yb)*x1) * inv
		A1, B1 := -(ya-yc)*inv, (x0-x2)*inv
		C1 := (-(x0-x2)*yc + (ya-yc)*x2) * inv
		A2, B2, C2 := -A0-A1, -B0-B1, 1-C0-C1
		grad := func(a, b, c float32) (float32, float32, float32) {
			return A0*a + A1*b + A2*c, B0*a + B1*b + B2*c, C0*a + C1*b + C2*c
		}
		zx, zy, zc := grad(z0, z1, z2)
		nxx, nxy, nxc := grad(n0[0], n1[0], n2[0])
		nyx, nyy, nyc := grad(n0[1], n1[1], n2[1])
		nzx, nzy, nzc := grad(n0[2], n1[2], n2[2])
		const eps = -1e-4
		edges := [3][3]float32{{A0, B0, C0}, {A1, B1, C1}, {A2, B2, C2}}
		for y := miny; y <= maxy; y++ {
			py := float32(y) + 0.5
			lo, hi := float32(minx)+0.5, float32(maxx)+0.5
			ok := true
			for _, e := range edges {
				a, c := e[0], e[1]*py+e[2]-eps
				switch {
				case a > 1e-9:
					lo = max(lo, -c/a)
				case a < -1e-9:
					hi = min(hi, -c/a)
				case c < 0:
					ok = false
				}
			}
			if !ok {
				continue
			}
			xs, xe := int(math.Ceil(float64(lo-0.5))), int(math.Floor(float64(hi-0.5)))
			xs, xe = max(xs, minx), min(xe, maxx)
			base := y * W
			for x := xs; x <= xe; x++ {
				px := float32(x) + 0.5
				z := zx*px + zy*py + zc
				i := base + x
				if z <= zb[i] {
					continue
				}
				zb[i] = z
				fid[i] = f
				nx := nxx*px + nxy*py + nxc
				ny := nyx*px + nyy*py + nyc
				nz := nzx*px + nzy*py + nzc
				nl := (nx*light[0] + ny*light[1] + nz*light[2]) / float32(math.Sqrt(float64(nx*nx+ny*ny+nz*nz)+1e-12))
				lvl := int(math.Floor(float64((nl-0.66)*12.8 + 0.5)))
				col[i] = tab[max(0, min(16, lvl+8))]
			}
		}
	}
	if y0 == 0 { // one count is enough; the bands add into it
		r.Stats.Drawn = 0
	}
	r.addDrawn(drawn)
}

var drawnMu sync.Mutex

func (r *ZRenderer) addDrawn(n int) {
	drawnMu.Lock()
	r.Stats.Drawn += n
	drawnMu.Unlock()
}

// outline puts a band round every shape that has something farther behind it (or nothing): the shape's own colour of
// line, on the far side of its edge, so a thin part keeps its width. Where several shapes reach a pixel the nearest wins.
//
// Whether a neighbour is "behind" is judged against the slope of the surface itself: a surface seen at a grazing angle
// falls away steeply from one pixel to the next, and the polygons of a smooth shell must not be taken for edges. The
// depth the surface would have at the neighbour, going on as it was, is the measure; only a drop beyond that is an edge.
func (r *ZRenderer) outline(s float32, ss, workers int) {
	if r.box.Empty() {
		return
	}
	W, H := r.w, r.h
	zb, fid, col := r.zb, r.fid, r.col
	band := 1 * ss
	T := 3.5 / s // a depth step of this much per pixel is an occlusion edge
	x0, y0 := max(0, r.box.Min.X-band-1), max(0, r.box.Min.Y-band-1)
	x1, y1 := min(W, r.box.Max.X+band+1), min(H, r.box.Max.Y+band+1)
	bx0, by0, bx1, by1 := max(0, r.box.Min.X), max(0, r.box.Min.Y), min(W, r.box.Max.X), min(H, r.box.Max.Y)

	// pass 1, rows shared among the workers: which drawn pixels are on an edge
	if len(r.edgePix) < workers {
		r.edgePix = make([][]int32, workers)
	}
	scan := func(k, ya, yb int) {
		list := r.edgePix[k][:0]
		for y := ya; y < yb; y++ {
			for x := bx0; x < bx1; x++ {
				i := y*W + x
				f := fid[i]
				if f < 0 {
					continue
				}
				if x == 0 || y == 0 || x == W-1 || y == H-1 {
					list = append(list, int32(i))
					continue
				}
				z := zb[i]
				for _, d := range [4]int{-1, 1, -W, W} {
					q := i + d
					fq := fid[q]
					if fq < 0 {
						list = append(list, int32(i))
						break
					}
					if fq == f {
						continue
					}
					// the depth the surface would have at q going on as it was, from the pixel on the other side
					var g float32
					if p := i - d; fid[p] >= 0 {
						if g = z - zb[p]; g > 8*T || g < -8*T {
							g = 0
						}
					}
					ag := g
					if ag < 0 {
						ag = -ag
					}
					if z+g-zb[q] > T+0.5*ag {
						list = append(list, int32(i))
						break
					}
				}
			}
		}
		r.edgePix[k] = list
	}
	if workers == 1 || by1-by0 < 64 {
		scan(0, by0, by1)
		workers = 1
	} else {
		var wg sync.WaitGroup
		for k := range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				scan(k, by0+(by1-by0)*k/workers, by0+(by1-by0)*(k+1)/workers)
			}()
		}
		wg.Wait()
	}

	// pass 2: the band round each edge pixel, in row order so the result does not depend on the worker count
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r.stampZ[y*W+x], r.stampC[y*W+x] = -1e30, 0
		}
	}
	rr := band*band + 1
	for k := 0; k < workers; k++ {
		for _, i32 := range r.edgePix[k] {
			i := int(i32)
			y, x := i/W, i%W
			z := zb[i]
			rim := r.rim[r.ftab[fid[i]]]
			for dy := -band; dy <= band; dy++ {
				py := y + dy
				if py < 0 || py >= H {
					continue
				}
				for dx := -band; dx <= band; dx++ {
					if dx*dx+dy*dy > rr {
						continue
					}
					px := x + dx
					if px < 0 || px >= W {
						continue
					}
					p := py*W + px
					d := max(zabs(dx), zabs(dy))
					if d == 0 {
						continue
					}
					if fid[p] >= 0 && z-zb[p] <= T*float32(d) {
						continue // not behind this shape
					}
					if z > r.stampZ[p] {
						r.stampZ[p], r.stampC[p] = z, rim
					}
				}
			}
		}
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if c := r.stampC[y*W+x]; c != 0 {
				col[y*W+x] = c
				r.edge[y*W+x] = 1
			}
		}
	}
	// the buffers now reach band pixels past the shapes
	r.box = image.Rect(x0, y0, x1, y1)
}

func zabs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// creases draws a one pixel line where two pieces of the model meet, and where a surface turns more than the part's
// crease angle at about the same depth. "About the same depth" allows for the slope of a surface seen at a grazing
// angle, so the polygons of a smooth shell do not draw lines.
func (r *ZRenderer) creases(s float32) {
	if r.box.Empty() {
		return
	}
	m := r.m
	W := r.w
	zb, fid, col := r.zb, r.fid, r.col
	T := 2.5 / s
	for y := max(1, r.box.Min.Y); y < min(r.h-1, r.box.Max.Y); y++ {
		for x := max(1, r.box.Min.X); x < min(W-1, r.box.Max.X); x++ {
			i := y*W + x
			f := fid[i]
			if f < 0 {
				continue
			}
			for _, d := range [2]int{1, W} {
				j := i + d
				g := fid[j]
				if g < 0 || g == f {
					continue
				}
				var slope float32
				if p := i - d; fid[p] >= 0 {
					if slope = zb[i] - zb[p]; slope < 0 {
						slope = -slope
					}
					if slope > 8*T {
						slope = 0
					}
				}
				dz := zb[i] - zb[j]
				if dz < 0 {
					dz = -dz
				}
				if dz > T+1.5*slope {
					continue
				}
				a, b := &m.face[f], &m.face[g]
				if a.grp != b.grp || a.n[0]*b.n[0]+a.n[1]*b.n[1]+a.n[2]*b.n[2] < a.cos {
					col[i] = r.crs[r.ftab[f]]
					r.edge[i] = 1
					break
				}
			}
		}
	}
}

// softenEdges blends the pixels on a colour edge with their neighbours (premultiplied by coverage, so the outer edge of
// a silhouette fades too). Only edge pixels are touched, which is why it costs a small part of drawing twice as large.
func (r *ZRenderer) softenEdges() {
	if r.box.Empty() {
		return
	}
	W := r.w
	col := r.col
	x0, y0 := max(1, r.box.Min.X-1), max(1, r.box.Min.Y-1)
	x1, y1 := min(W-1, r.box.Max.X+1), min(r.h-1, r.box.Max.Y+1)
	// work on a copy of the rows so a blended pixel does not feed its neighbour
	if len(r.stampC) != len(col) {
		return
	}
	copy(r.stampC, col)
	src := r.stampC
	lum := func(c uint32) int { return int(c&255)*30 + int(c>>8&255)*59 + int(c>>16&255)*11 }
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := y*W + x
			if r.edge[i] != 0 && src[i] != 0 && r.edge[i-1]|r.edge[i+1]|r.edge[i-W]|r.edge[i+W] != 0 {
				continue // a line of the outline or a crease stays as drawn: a thin line blurred into dashes
			}
			c := src[i]
			l, r2, u, d := src[i-1], src[i+1], src[i-W], src[i+W]
			if c != 0 && l != 0 && r2 != 0 && u != 0 && d != 0 {
				lc := lum(c)
				if absInt(lc-lum(l)) < 1800 && absInt(lc-lum(r2)) < 1800 && absInt(lc-lum(u)) < 1800 && absInt(lc-lum(d)) < 1800 {
					continue
				}
			} else if c == 0 && l == 0 && r2 == 0 && u == 0 && d == 0 {
				continue
			}
			// 3x3 weights 1 2 1 / 2 4 2 / 1 2 1 over covered pixels; coverage is the weight of covered pixels
			var sr, sg, sb, wc, wt int
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					w := (2 - absInt(dx)) * (2 - absInt(dy))
					wt += w
					if q := src[i+dy*W+dx]; q != 0 {
						sr, sg, sb, wc = sr+int(q&255)*w, sg+int(q>>8&255)*w, sb+int(q>>16&255)*w, wc+w
					}
				}
			}
			if wc == 0 {
				continue
			}
			nr, ng, nb := sr/wc, sg/wc, sb/wc
			a := wc * 255 / wt // coverage: a pixel at the rim of the silhouette is partly transparent
			if c != 0 && wc == wt {
				a = 255
			}
			col[i] = uint32(a)<<24 | uint32(nb)<<16 | uint32(ng)<<8 | uint32(nr)
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// resolve turns the buffer into the picture, averaging 2x2 samples when drawn at twice the size.
func (r *ZRenderer) resolve(o ZOptions, ss int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, max(1, o.W), max(1, o.H)))
	if r.box.Empty() {
		return img
	}
	if ss == 1 {
		for y := r.box.Min.Y; y < r.box.Max.Y && y < img.Rect.Dy(); y++ {
			for x := r.box.Min.X; x < r.box.Max.X && x < img.Rect.Dx(); x++ {
				c := r.col[y*r.w+x]
				if c == 0 {
					continue
				}
				p := img.Pix[y*img.Stride+4*x:]
				p[0], p[1], p[2], p[3] = uint8(c), uint8(c>>8), uint8(c>>16), uint8(c>>24)
			}
		}
		return img
	}
	for y := r.box.Min.Y / 2; y < (r.box.Max.Y+1)/2 && y < img.Rect.Dy(); y++ {
		for x := r.box.Min.X / 2; x < (r.box.Max.X+1)/2 && x < img.Rect.Dx(); x++ {
			var cr, cg, cb, n uint32
			for j := range 2 {
				for i := range 2 {
					c := r.col[(2*y+j)*r.w+2*x+i]
					if c != 0 {
						cr, cg, cb, n = cr+c&255, cg+c>>8&255, cb+c>>16&255, n+1
					}
				}
			}
			if n != 0 {
				p := img.Pix[y*img.Stride+4*x:]
				p[0], p[1], p[2], p[3] = uint8(cr/n), uint8(cg/n), uint8(cb/n), uint8(n*255/4)
			}
		}
	}
	return img
}

// glows paints the lights of the model over the picture, those not hidden behind a surface.
func (r *ZRenderer) glows(img *image.NRGBA, o ZOptions, ss int, right, up, dir [3]float32, s, cx, cy float32) {
	m := r.m
	pal := m.palette(o.Palette)
	hurt := make([]bool, len(m.Zones))
	for _, z := range o.Damage {
		if i, ok := slices.BinarySearch(m.Zones, z); ok {
			hurt[i] = true
		}
	}
	for _, g := range m.glows {
		if nd := g.dir[0]*dir[0] + g.dir[1]*dir[1] + g.dir[2]*dir[2]; nd < -0.3 {
			continue
		}
		x := (cx + s*(right[0]*g.at[0]+right[1]*g.at[1]+right[2]*g.at[2])) / float32(ss)
		y := (cy - s*(up[0]*g.at[0]+up[1]*g.at[1]+up[2]*g.at[2])) / float32(ss)
		z := dir[0]*g.at[0] + dir[1]*g.at[1] + dir[2]*g.at[2]
		bx, by := int(x*float32(ss)), int(y*float32(ss))
		if bx < 0 || by < 0 || bx >= r.w || by >= r.h {
			continue
		}
		if r.zb[by*r.w+bx] > z+m.Radius*0.02 { // behind a surface
			continue
		}
		c := g.rgb
		if g.col != "" {
			c = zGlowColour(g.col, pal)
		}
		if g.zone >= 0 && int(g.zone) < len(hurt) && hurt[g.zone] {
			c = rgb{255, 42, 26}
		}
		rad := max(1.5, g.r*s/float32(ss)*0.9)
		for yy := int(y - rad); yy <= int(y+rad); yy++ {
			for xx := int(x - rad); xx <= int(x+rad); xx++ {
				if xx < 0 || yy < 0 || xx >= img.Rect.Dx() || yy >= img.Rect.Dy() {
					continue
				}
				dx, dy := float32(xx)+0.5-x, float32(yy)+0.5-y
				d := float32(math.Sqrt(float64(dx*dx+dy*dy))) / rad
				if d >= 1 {
					continue
				}
				col, a := c, 0.95*(1-(d-0.28)/0.72)
				if d < 0.28 {
					k := d / 0.28
					col, a = blend(rgb{255, 255, 255}, c, k), 1-0.05*k
				}
				over(img.Pix[yy*img.Stride+4*xx:][:4], col, a)
			}
		}
	}
}

func zGlowColour(name string, pal *zpal) rgb {
	if len(name) > 0 && name[0] == '@' {
		if c, ok := pal.glow[name[1:]]; ok {
			return c
		}
		return rgb{159, 216, 255}
	}
	var v uint64
	h := name
	if len(h) > 0 && h[0] == '#' {
		h = h[1:]
	}
	for _, ch := range h {
		var d uint64
		switch {
		case ch >= '0' && ch <= '9':
			d = uint64(ch - '0')
		case ch >= 'a' && ch <= 'f':
			d = uint64(ch-'a') + 10
		case ch >= 'A' && ch <= 'F':
			d = uint64(ch-'A') + 10
		}
		v = v<<4 | d
	}
	if len(h) == 3 {
		return rgb{float32(v >> 8 & 15 * 17), float32(v >> 4 & 15 * 17), float32(v & 15 * 17)}
	}
	return rgb{float32(v >> 16 & 255), float32(v >> 8 & 255), float32(v & 255)}
}

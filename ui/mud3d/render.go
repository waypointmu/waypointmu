// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// Drawing, in two steps. geometry rasterises one (model, angle, level, size) into a buffer of
// material ids: no colours. paint turns the ids into a picture for a palette and a damage set, so
// a change of either does not rasterise again. The look follows cairn's reference renderer
// (cairn-lua src/mud3ddraw.lua).

import (
	"image"
	"math"
	"runtime"
	"slices"
	"sync"
)

// Widths are the picture widths drawn; the height is three quarters of the width.
var Widths = [...]int{48, 64, 96, 128, 160, 224, 320, 448, 640, 896, 1280}

// SnapWidth is the smallest drawn width of at least w pixels (the largest when w is past it).
func SnapWidth(w int) int {
	for _, b := range Widths {
		if b >= w {
			return b
		}
	}
	return Widths[len(Widths)-1]
}

type level struct {
	width   float64 // the reference drawing's own width: line and glow sizes are of this
	shade   float64
	sweep   bool // the diagonal gradient
	outline bool
	lines   int // 2: creases, 3: panel lines
	glow    float64
	ghost   bool
}

var levels = [4]level{
	{width: 240, shade: 8, glow: 3},
	{width: 320, shade: 6, outline: true, glow: 2},
	{width: 640, shade: 3, sweep: true, outline: true, lines: 2, ghost: true},
	{width: 640, shade: 1, sweep: true, outline: true, lines: 3, ghost: true},
}

// A sample is the paint order of what covers it (high 16 bits) and a material (low 16).
const matMask = 0xffff

const maxMaterials = 8192

const maxSides = 64

const (
	kindFill uint8 = iota
	kindRim        // the silhouette
	kindCrease
	kindPanel
)

type material struct {
	slot, zone uint16
	level      int8
	kind       uint8
}

type glowAt struct {
	x, y, r, alpha float32
	glow, zone     uint16
	order          uint32
}

type geometry struct {
	w, h, ss int
	lod      int
	s        float32 // pixels per model unit
	ids      []uint32
	mats     []material // mats[i] is material i+1
	glows    []glowAt
	ghost    []float32 // polygons that show through the hull when their zone is damaged: n, zone, points
	box      image.Rectangle
}

func (g *geometry) bytes() int {
	return 4*len(g.ids) + 6*len(g.mats) + 24*len(g.glows) + 4*len(g.ghost) + 200
}

type raster struct {
	buf    []uint32
	w, h   int
	budget int // samples that may still be written: a file of huge overlapping faces stays cheap
	x0, y0 int
	x1, y1 int
}

// poly fills a polygon (even-odd) given in sample coordinates.
func (r *raster) poly(p []float32, value uint32) {
	n := len(p) / 2
	if n < 3 || r.budget <= 0 {
		return
	}
	lo, hi := p[1], p[1]
	for j := 3; j < len(p); j += 2 {
		lo, hi = min(lo, p[j]), max(hi, p[j])
	}
	top := max(0, int(math.Ceil(float64(max(lo, -1)-0.5))))
	bottom := min(r.h-1, int(math.Floor(float64(min(hi, float32(r.h)+1)-0.5))))
	var xs [maxSides + 2]float32
	for y := top; y <= bottom; y++ {
		yc := float32(y) + 0.5
		k := 0
		px, py := p[2*n-2], p[2*n-1]
		for j := 0; j < 2*n; j += 2 {
			qx, qy := p[j], p[j+1]
			if (py <= yc) != (qy <= yc) && k < len(xs) {
				xs[k] = px + (yc-py)/(qy-py)*(qx-px)
				k++
			}
			px, py = qx, qy
		}
		if k == 2 {
			if xs[0] > xs[1] {
				xs[0], xs[1] = xs[1], xs[0]
			}
		} else {
			slices.Sort(xs[:k])
		}
		r.budget -= n
		for i := 0; i+1 < k; i += 2 {
			from := max(0, int(max(xs[i], -1)+0.5))
			to := min(r.w, int(min(xs[i+1], float32(r.w)+1)+0.5))
			if from >= to {
				continue
			}
			r.budget -= to - from
			row := r.buf[y*r.w+from : y*r.w+to]
			for x := range row {
				row[x] = value
			}
			r.x0, r.x1 = min(r.x0, from), max(r.x1, to)
			r.y0, r.y1 = min(r.y0, y), max(r.y1, y+1)
		}
		if r.budget <= 0 {
			return
		}
	}
}

// polyFn fills a polygon like poly, with the value of each sample given by fn (smooth shading changes it across the face).
func (r *raster) polyFn(p []float32, fn func(x, y int) uint32) {
	n := len(p) / 2
	if n < 3 || r.budget <= 0 {
		return
	}
	lo, hi := p[1], p[1]
	for j := 3; j < len(p); j += 2 {
		lo, hi = min(lo, p[j]), max(hi, p[j])
	}
	top := max(0, int(math.Ceil(float64(max(lo, -1)-0.5))))
	bottom := min(r.h-1, int(math.Floor(float64(min(hi, float32(r.h)+1)-0.5))))
	var xs [maxSides + 2]float32
	for y := top; y <= bottom; y++ {
		yc := float32(y) + 0.5
		k := 0
		px, py := p[2*n-2], p[2*n-1]
		for j := 0; j < 2*n; j += 2 {
			qx, qy := p[j], p[j+1]
			if (py <= yc) != (qy <= yc) && k < len(xs) {
				xs[k] = px + (yc-py)/(qy-py)*(qx-px)
				k++
			}
			px, py = qx, qy
		}
		slices.Sort(xs[:k])
		r.budget -= n
		for i := 0; i+1 < k; i += 2 {
			from := max(0, int(max(xs[i], -1)+0.5))
			to := min(r.w, int(min(xs[i+1], float32(r.w)+1)+0.5))
			if from >= to {
				continue
			}
			r.budget -= to - from
			row := r.buf[y*r.w+from : y*r.w+to]
			for x := range row {
				row[x] = fn(from+x, y)
			}
			r.x0, r.x1 = min(r.x0, from), max(r.x1, to)
			r.y0, r.y1 = min(r.y0, y), max(r.y1, y+1)
		}
		if r.budget <= 0 {
			return
		}
	}
}

// planeFit finds a, b, c so that a*x + b*y + c follows the values v at the points (least squares). ok is false when the
// points do not span a plane.
func planeFit(xs, ys, vs []float64) (a, b, c float64, ok bool) {
	n := float64(len(xs))
	var sx, sy, sxx, sxy, syy, sv, sxv, syv float64
	for i := range xs {
		sx, sy, sxx, sxy, syy = sx+xs[i], sy+ys[i], sxx+xs[i]*xs[i], sxy+xs[i]*ys[i], syy+ys[i]*ys[i]
		sv, sxv, syv = sv+vs[i], sxv+xs[i]*vs[i], syv+ys[i]*vs[i]
	}
	det := sxx*(syy*n-sy*sy) - sxy*(sxy*n-sy*sx) + sx*(sxy*sy-syy*sx)
	if math.Abs(det) < 1e-9 {
		return 0, 0, sv / n, false
	}
	a = (sxv*(syy*n-sy*sy) - sxy*(syv*n-sy*sv) + sx*(syv*sy-syy*sv)) / det
	b = (sxx*(syv*n-sv*sy) - sxv*(sxy*n-sy*sx) + sx*(sxy*sv-syv*sx)) / det
	c = (sxx*(syy*sv-syv*sy) - sxy*(sxy*sv-syv*sx) + sxv*(sxy*sy-syy*sx)) / det
	return a, b, c, true
}

// line is a segment of width w, with square ends.
func (r *raster) line(ax, ay, bx, by, w float32, value uint32) {
	dx, dy := bx-ax, by-ay
	ln := float32(math.Sqrt(float64(dx*dx + dy*dy)))
	if !(ln > 0.001) {
		return
	}
	ex, ey := dx/ln*w/2, dy/ln*w/2
	ax, ay, bx, by = ax-ex*0.7, ay-ey*0.7, bx+ex*0.7, by+ey*0.7
	q := [8]float32{ax - ey, ay + ex, bx - ey, by + ex, bx + ey, by - ex, ax + ey, ay - ex}
	r.poly(q[:], value)
}

// worker is the memory one drawing needs besides its geometry; reused.
type worker struct {
	x, y  []float32
	order []int32
	stack []int32
	mats  map[material]uint32
}

var workers = sync.Pool{New: func() any { return &worker{mats: map[material]uint32{}} }}

// walk lists the faces far to near for a viewing direction, back faces left out. No recursion.
func (wk *worker) walk(m *Model, dx, dy, dz float32) {
	wk.order, wk.stack = wk.order[:0], append(wk.stack[:0], 0)
	if len(m.first) == 0 { // a model of a version 2 kind that has no faces
		wk.stack = wk.stack[:0]
		return
	}
	toward := func(n int) float32 { return m.normals[3*n]*dx + m.normals[3*n+1]*dy + m.normals[3*n+2]*dz }
	for len(wk.stack) > 0 {
		i := wk.stack[len(wk.stack)-1]
		wk.stack = wk.stack[:len(wk.stack)-1]
		if i < 0 {
			i = ^i
			for f := m.first[i]; f < m.first[i]+m.count[i]; f++ {
				if m.fk[f] == 0 || toward(int(m.fn[f])) > 0.0005 {
					wk.order = append(wk.order, f)
				}
			}
			continue
		}
		far, near := m.back[i], m.front[i]
		if p := m.plane[i]; p >= 0 && !(toward(int(p)) > 0) {
			far, near = near, far
		}
		if near >= 0 {
			wk.stack = append(wk.stack, near)
		}
		if m.count[i] > 0 {
			wk.stack = append(wk.stack, ^i)
		}
		if far >= 0 {
			wk.stack = append(wk.stack, far)
		}
	}
}

func clampCoord(v float64) float32 {
	if !(v > -1e5) { // also NaN
		return -1e5
	}
	return float32(min(v, 1e5))
}

// samples is how finely a picture of this width is sampled each way. Small pictures take more:
// their lines are thinner than a pixel, and must fade as they would in a large picture made small.
func samples(w int) int {
	if w <= 160 {
		return 4
	}
	return 2
}

// rasterise makes the geometry of one view, w pixels wide, with ss*ss samples a pixel.
func rasterise(m *Model, az, el, lod, w, ss int) *geometry {
	l := levels[lod]
	h := w * 3 / 4
	wk := workers.Get().(*worker)
	defer workers.Put(wk)
	clear(wk.mats)

	a, e := float64(az)*math.Pi/180, float64(el)*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	right := [3]float64{sa, -ca, 0}
	up := [3]float64{-se * ca, -se * sa, ce}
	dir := [3]float64{ce * ca, ce * sa, se}
	var light [3]float64
	ll := 0.0
	for i := range light {
		light[i] = -0.42*right[i] + 0.6*up[i] + 0.68*dir[i]
		ll += light[i] * light[i]
	}
	ll = math.Sqrt(ll)
	for i := range light {
		light[i] /= ll
	}
	s := 0.48 * min(float64(w), float64(h)*m.aspect) / m.radius
	g := &geometry{w: w, h: h, ss: ss, lod: lod, s: float32(s), ids: make([]uint32, w*ss*h*ss)}

	// projected corners, in sample units
	nv := len(m.vx)
	if cap(wk.x) < nv {
		wk.x, wk.y = make([]float32, nv), make([]float32, nv)
	}
	wk.x, wk.y = wk.x[:nv], wk.y[:nv]
	cx, cy, scale := float64(w)/2, float64(h)/2, float64(ss)
	for i := range nv {
		px, py, pz := float64(m.vx[i]), float64(m.vy[i]), float64(m.vz[i])
		wk.x[i] = clampCoord((cx + s*(right[0]*px+right[1]*py+right[2]*pz)) * scale)
		wk.y[i] = clampCoord((cy - s*(up[0]*px+up[1]*py+up[2]*pz)) * scale)
	}
	dx, dy, dz := float32(dir[0]), float32(dir[1]), float32(dir[2])
	wk.walk(m, dx, dy, dz)

	r := &raster{buf: g.ids, w: w * ss, h: h * ss, budget: 48*len(g.ids) + 4_000_000, x0: w * ss, y0: h * ss}
	unit := float64(w) / l.width // pixels per unit of the reference drawing
	lw := float32(max(0.55, min(3, m.lineWidth*s/unit)) * unit * scale)
	lw = max(lw, 1)
	mat := func(k material) uint32 {
		if id, ok := wk.mats[k]; ok {
			return id
		}
		if len(g.mats) >= maxMaterials {
			return 1
		}
		g.mats = append(g.mats, k)
		id := uint32(len(g.mats))
		wk.mats[k] = id
		return id
	}
	away := func(o int) bool {
		return !(m.normals[3*o]*dx+m.normals[3*o+1]*dy+m.normals[3*o+2]*dz > 0.0005)
	}
	// silhouette edges, wider, under everything: only their outer half shows
	if l.outline {
		for _, f := range wk.order {
			k := int(m.fk[f])
			first := int(m.fat[f])
			for j := range k {
				c := int(m.code[first+j])
				var o int
				switch {
				case c > 0:
					o = c - 1
				case c <= -10:
					o = -c - 10
				default:
					continue
				}
				if o < len(m.normals)/3 && away(o) {
					p, q := m.corner[first+j], m.corner[first+(j+1)%k]
					r.line(wk.x[p], wk.y[p], wk.x[q], wk.y[q], lw*1.7, mat(material{slot: m.fslot[f], zone: m.fzone[f], kind: kindRim}))
				}
			}
		}
	}
	var pts [2 * maxSides]float32
	for i, f := range wk.order {
		n := int(m.fn[f])
		nx, ny, nz := m.normals[3*n], m.normals[3*n+1], m.normals[3*n+2]
		nd := nx*dx + ny*dy + nz*dz
		k := int(m.fk[f])
		first := int(m.fat[f])
		order := uint32(i+1) << 16
		if k == 0 {
			g0 := m.glows[m.fslot[f]]
			radius := float64(g0.radius) * s
			alpha := max(0, min(1, 0.55+0.75*nd))
			if alpha > 0.02 && radius/unit >= l.glow {
				p := m.corner[first]
				g.glows = append(g.glows, glowAt{x: wk.x[p] / float32(ss), y: wk.y[p] / float32(ss), r: float32(min(radius, 1e5)),
					alpha: alpha, glow: m.fslot[f], zone: m.fzone[f], order: order >> 16})
			}
			continue
		}
		lvl := 0.0
		if m.haloR == 0 {
			lvl = math.Floor((float64(nx)*light[0]+float64(ny)*light[1]+float64(nz)*light[2]-0.66)*0.8*48/l.shade+0.5) * l.shade
			lvl = max(-127, min(127, lvl))
		}
		for j := range k {
			c := m.corner[first+j]
			pts[2*j], pts[2*j+1] = wk.x[c], wk.y[c]
		}
		fill := material{slot: m.fslot[f], zone: m.fzone[f], level: int8(lvl), kind: kindFill}
		smooth := m.smoothFace != nil && m.smoothFace[f] && m.haloR == 0
		if smooth {
			// the shade runs across the face: each corner's own level, fitted by a plane over the face's samples
			var cx, cy, cv [maxSides]float64
			for j := range k {
				c := first + j
				nn := m.cornerN[3*c : 3*c+3]
				lv := (float64(nn[0])*light[0] + float64(nn[1])*light[1] + float64(nn[2])*light[2] - 0.66) * 0.8 * 48
				cx[j], cy[j], cv[j] = float64(pts[2*j]), float64(pts[2*j+1]), max(-127, min(127, lv))
			}
			a, b, c0, ok := planeFit(cx[:k], cy[:k], cv[:k])
			step := max(l.shade, 3)
			if ok {
				r.polyFn(pts[:2*k], func(x, y int) uint32 {
					lv := a*(float64(x)+0.5) + b*(float64(y)+0.5) + c0
					q := math.Floor(max(-127, min(127, lv))/step+0.5) * step
					return order | mat(material{slot: m.fslot[f], zone: m.fzone[f], level: int8(q), kind: kindFill})
				})
			} else {
				q := math.Floor(max(-127, min(127, c0))/step+0.5) * step
				fill.level = int8(q)
				r.poly(pts[:2*k], order|mat(fill))
			}
		} else {
			r.poly(pts[:2*k], order|mat(fill))
		}
		if l.ghost && k >= 3 && len(g.ghost) < 1<<17 && m.Zones[m.fzone[f]] != "hull" {
			g.ghost = append(g.ghost, float32(k), float32(m.fzone[f]))
			g.ghost = append(g.ghost, pts[:2*k]...)
		}
		if !l.outline || l.lines == 0 {
			continue
		}
		for j := range k {
			c := int(m.code[first+j])
			if c == 0 {
				continue
			}
			silhouette := false
			if c > 0 && c-1 < len(m.normals)/3 {
				silhouette = away(c - 1)
			} else if c <= -10 && -c-10 < len(m.normals)/3 {
				silhouette = away(-c - 10)
			}
			line := fill
			var width float32
			switch {
			case silhouette:
				line.kind, line.level, width = kindRim, 0, lw
			case smooth:
				// a rounded surface has no panel lines; an edge sharper than creaseLine is drawn, once, between two faces
				// that both show (a silhouette was drawn above)
				at := first + j
				nb := m.cornerNb[at]
				if !m.cornerCrease[at] || (nb >= 0 && (away(int(m.fn[nb])) || int32(f) > nb)) {
					continue
				}
				line.kind, width = kindCrease, lw*0.7
			case c == -2:
				if l.lines < 3 {
					continue
				}
				line.kind, width = kindPanel, lw*0.6
			case c < 0:
				if l.lines < 2 {
					continue
				}
				line.kind, width = kindCrease, lw*0.7
			default:
				continue
			}
			p, q := m.corner[first+j], m.corner[first+(j+1)%k]
			r.line(wk.x[p], wk.y[p], wk.x[q], wk.y[q], max(width, 1), order|mat(line))
		}
	}
	// the pixels anything was written to
	if r.x1 > r.x0 && r.y1 > r.y0 {
		g.box = image.Rect(r.x0/ss, r.y0/ss, (r.x1+ss-1)/ss, (r.y1+ss-1)/ss)
	}
	return g
}

const sweeps = 64

var damageRamp = [3]rgb{{255, 160, 128}, {232, 56, 42}, {116, 16, 16}}

func rampAt(c *[3]rgb, t float32) rgb {
	a, b, k := c[2], c[1], t*2
	if t >= 0.5 {
		a, b, k = c[1], c[0], (t-0.5)*2
	}
	return rgb{a[0] + (b[0]-a[0])*k, a[1] + (b[1]-a[1])*k, a[2] + (b[2]-a[2])*k}
}

func blend(a, b rgb, k float32) rgb {
	return rgb{a[0] + (b[0]-a[0])*k, a[1] + (b[1]-a[1])*k, a[2] + (b[2]-a[2])*k}
}

func pack(c rgb) uint32 {
	r := uint32(max(0, min(255, c[0]+0.5)))
	g := uint32(max(0, min(255, c[1]+0.5)))
	b := uint32(max(0, min(255, c[2]+0.5)))
	return r | g<<8 | b<<16
}

// closed is the material at sample i, with the gaps one sample wide that splitting faces leaves
// where their edges meet filled in (the SVG renderers hide them by stroking every face). Only
// samples of partly covered pixels are asked about, so it costs next to nothing.
func (g *geometry) closed(i int) uint32 {
	v := g.ids[i] & matMask
	if v != 0 {
		return v
	}
	wide := g.w * g.ss
	if x := i % wide; x > 0 && x < wide-1 && g.ids[i+1] != 0 {
		if a := g.ids[i-1] & matMask; a != 0 {
			return a
		}
	}
	if i >= wide && i+wide < len(g.ids) && g.ids[i+wide] != 0 {
		return g.ids[i-wide] & matMask
	}
	return 0
}

// paint colours the geometry. v's palette and damage must be ones the model knows (known).
func paint(m *Model, g *geometry, v View) *image.NRGBA {
	l := levels[g.lod]
	pal := m.palettes[v.Palette]
	own := m.palettes[m.faction]
	hurt := make([]bool, len(m.Zones))
	hurtAny := false
	for _, z := range v.Damage {
		if i, ok := slices.BinarySearch(m.Zones, z); ok {
			hurt[i], hurtAny = true, true
		}
	}
	ramps := slices.Clone(m.slots)
	for i, name := range m.slotNames {
		if e, ok := pal[name]; ok && e.ramp != nil {
			ramps[i] = *e.ramp
		}
	}

	// a colour for each material at each step of the diagonal sweep
	table := make([]uint32, (len(g.mats)+1)*sweeps)
	for i, k := range g.mats {
		row := table[(i+1)*sweeps : (i+2)*sweeps]
		rp := &ramps[k.slot]
		rim := rp.rim
		if hurt[k.zone] {
			rim = rgb{255, 200, 184}
		}
		if k.kind == kindRim {
			c := pack(rim)
			for x := range row {
				row[x] = c
			}
			continue
		}
		var stops [5]rgb
		for s := range stops {
			t := max(0, min(1, 0.5+float32(k.level)/48+float32(2-s)*0.2))
			if !l.sweep {
				t = max(0, min(1, 0.5+float32(k.level)/48))
			}
			if m.haloR != 0 {
				t = 0.5
			}
			c := rampAt(&rp.c, t)
			if hurt[k.zone] {
				c = blend(c, rampAt(&damageRamp, t), 0.82)
			}
			switch k.kind {
			case kindCrease:
				c = blend(c, rim, 0.72)
			case kindPanel:
				c = blend(c, rim, 0.45)
			}
			stops[s] = c
		}
		for x := range row {
			t := float32(x) / (sweeps - 1) * 4
			s := min(3, int(t))
			row[x] = pack(blend(stops[s], stops[s+1], t-float32(s)))
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, g.w, g.h))
	box := g.box
	if box.Empty() {
		box = image.Rectangle{}
	}
	cx, cy := float64(g.w)/2, float64(g.h)/2
	reach := max(1, min(1e6, m.radius*float64(g.s)*0.7))
	// the sweep step of pixel (x, y), in 16.16 fixed point: it runs from the upper left
	step := int64(float64(sweeps-1) / (4 * reach) * 65536)
	start := int64((0.5 - cx + reach + 0.5 - cy + reach) * float64(step))
	rows := func(y0, y1 int) {
		wide := g.w * g.ss
		for y := y0; y < y1; y++ {
			out := img.Pix[y*img.Stride:]
			at := start + int64(y+box.Min.X)*step
			if g.ss == 2 {
				a := g.ids[2*y*wide : (2*y+1)*wide]
				b := g.ids[(2*y+1)*wide : (2*y+2)*wide]
				for x := box.Min.X; x < box.Max.X; x, at = x+1, at+step {
					sw := int(max(0, min(sweeps-1, at>>16)))
					s0, s1, s2, s3 := a[2*x]&matMask, a[2*x+1]&matMask, b[2*x]&matMask, b[2*x+1]&matMask
					p := out[4*x : 4*x+4 : 4*x+4]
					if s0 == s1 && s0 == s2 && s0 == s3 {
						if s0 != 0 {
							c := table[int(s0)*sweeps+sw]
							p[0], p[1], p[2], p[3] = uint8(c), uint8(c>>8), uint8(c>>16), 255
						}
						continue
					}
					var r, gr, bl, n uint32
					if s0 == 0 || s1 == 0 || s2 == 0 || s3 == 0 {
						i, j := 2*y*wide+2*x, (2*y+1)*wide+2*x
						s0, s1, s2, s3 = g.closed(i), g.closed(i+1), g.closed(j), g.closed(j+1)
					}
					for _, s := range [4]uint32{s0, s1, s2, s3} {
						if s != 0 {
							c := table[int(s)*sweeps+sw]
							r, gr, bl, n = r+c&255, gr+c>>8&255, bl+c>>16, n+1
						}
					}
					if n != 0 {
						p[0], p[1], p[2], p[3] = uint8(r/n), uint8(gr/n), uint8(bl/n), uint8(n*255/4)
					}
				}
				continue
			}
			samples := uint32(g.ss * g.ss)
			for x := box.Min.X; x < box.Max.X; x, at = x+1, at+step {
				sw := int(max(0, min(sweeps-1, at>>16)))
				var r, gr, bl, n uint32
				for j := range g.ss {
					at := (y*g.ss+j)*wide + x*g.ss
					for i := range g.ss {
						if s := g.closed(at + i); s != 0 {
							c := table[int(s)*sweeps+sw]
							r, gr, bl, n = r+c&255, gr+c>>8&255, bl+c>>16, n+1
						}
					}
				}
				if n != 0 {
					p := out[4*x : 4*x+4 : 4*x+4]
					p[0], p[1], p[2], p[3] = uint8(r/n), uint8(gr/n), uint8(bl/n), uint8(n*255/samples)
				}
			}
		}
	}
	bands(box, rows)
	if m.globe != nil || m.vortex != nil || m.field != nil || m.sprite != nil {
		// the globe and the vortex are drawn under the model's faces
		var base *image.NRGBA
		if m.globe != nil {
			base = paintBall(m, g, v, ramps)
		}
		if m.vortex != nil {
			base = paintVortex(m, g, v, ramps, base)
		}
		if m.field != nil {
			base = paintField(m, g, v, ramps, base)
		}
		if m.sprite != nil {
			base = paintSprite(m, g, v, ramps, base)
		}
		if !box.Empty() {
			compose(base, img, box)
		}
		img = base
	}
	paintGlows(m, g, img, hurt, pal, own)
	if m.haloR != 0 {
		paintGlobe(img, cx, cy, min(1e5, m.haloR*float64(g.s)), 2.2*float64(g.s), m.halo, m.globe == nil)
	}
	if hurtAny && l.ghost {
		paintGhost(g, img, hurt)
	}
	return img
}

// bands runs fn over the box's rows, on a few cores when the box is large.
func bands(box image.Rectangle, fn func(y0, y1 int)) {
	n := min(4, runtime.GOMAXPROCS(0))
	if box.Dx()*box.Dy() < 200_000 || n < 2 {
		fn(box.Min.Y, box.Max.Y)
		return
	}
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(box.Min.Y+box.Dy()*i/n, box.Min.Y+box.Dy()*(i+1)/n)
		}()
	}
	wg.Wait()
}

// over puts a colour of opacity a on one pixel (straight alpha).
func over(p []uint8, c rgb, a float32) {
	if a <= 0 {
		return
	}
	a = min(a, 1)
	under := float32(p[3]) / 255 * (1 - a)
	out := a + under
	for i := range 3 {
		p[i] = uint8(max(0, min(255, (c[i]*a+float32(p[i])*under)/out+0.5)))
	}
	p[3] = uint8(min(255, out*255+0.5))
}

func paintGlows(m *Model, g *geometry, img *image.NRGBA, hurt []bool, pal, own map[string]paletteEntry) {
	budget := 8 * g.w * g.h
	wide := g.w * g.ss
	share := 1 / float32(g.ss*g.ss)
	for _, gl := range g.glows {
		gc := m.glows[gl.glow].colour
		c := gc.c
		if hurt[gl.zone] {
			c = rgb{255, 42, 26}
		} else if gc.name != "" {
			e, ok := pal[gc.name]
			if !ok {
				e, ok = own[gc.name]
			}
			if !ok || e.ramp != nil || e.colour.name != "" {
				c = rgb{159, 216, 255}
			} else {
				c = e.colour.c
			}
		}
		x0, x1 := max(0, int(max(gl.x-gl.r, -1))), min(g.w, int(min(gl.x+gl.r, float32(g.w)))+1)
		y0, y1 := max(0, int(max(gl.y-gl.r, -1))), min(g.h, int(min(gl.y+gl.r, float32(g.h)))+1)
		if x1 <= x0 || y1 <= y0 || !(gl.r > 0) {
			continue
		}
		if budget -= (x1 - x0) * (y1 - y0); budget < 0 {
			return
		}
		inv := 1 / gl.r
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				dx, dy := float32(x)+0.5-gl.x, float32(y)+0.5-gl.y
				d := float32(math.Sqrt(float64(dx*dx+dy*dy))) * inv
				if d >= 1 {
					continue
				}
				// what was painted after the glow hides it
				visible := 0
				for j := range g.ss {
					for i := range g.ss {
						if g.ids[(y*g.ss+j)*wide+x*g.ss+i]>>16 <= gl.order {
							visible++
						}
					}
				}
				if visible == 0 {
					continue
				}
				col, a := c, 0.95*(1-(d-0.28)/0.72)
				if d < 0.28 {
					k := d / 0.28
					col, a = blend(rgb{255, 255, 255}, c, k), 1-0.05*k
				}
				over(img.Pix[y*img.Stride+4*x:][:4], col, a*gl.alpha*float32(visible)*share)
			}
		}
	}
}

// paintGlobe shades a planet made of faces as a ball and rings its edge; a globe shades itself (shaded false).
func paintGlobe(img *image.NRGBA, cx, cy, r, ring float64, halo rgb, shaded bool) {
	if !(r > 0) {
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	fx, fy, fr := cx-r+0.68*r, cy-r+0.6*r, 1.6*r
	white, black := rgb{255, 255, 255}, rgb{}
	reach := r + ring
	for y := max(0, int(cy-reach-1)); y < min(h, int(cy+reach+2)); y++ {
		for x := max(0, int(cx-reach-1)); x < min(w, int(cx+reach+2)); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			d := math.Hypot(px-cx, py-cy)
			p := img.Pix[y*img.Stride+4*x:][:4]
			if cover := min(1, r-d+0.5); shaded && cover > 0 {
				t := float32(math.Hypot(px-fx, py-fy) / fr)
				switch {
				case t < 0.38:
					over(p, white, 0.34*(1-t/0.38)*float32(cover))
				case t < 0.62:
					over(p, black, 0.12*(t-0.38)/0.24*float32(cover))
				default:
					over(p, black, (0.12+0.66*min(1, (t-0.62)/0.38))*float32(cover))
				}
			}
			if cover := min(1, ring/2-math.Abs(d-r)+0.5); cover > 0 {
				over(p, halo, 0.9*float32(cover))
			}
		}
	}
}

// paintGhost shows the damaged parts faintly through the hull.
func paintGhost(g *geometry, img *image.NRGBA, hurt []bool) {
	r := &raster{w: g.w * g.ss, h: g.h * g.ss, budget: 4 * len(g.ids), x0: g.w * g.ss, y0: g.h * g.ss}
	var mask []uint32
	for i := 0; i < len(g.ghost); {
		n, zone := int(g.ghost[i]), int(g.ghost[i+1])
		pts := g.ghost[i+2 : i+2+2*n]
		i += 2 + 2*n
		if !hurt[zone] {
			continue
		}
		if mask == nil {
			mask = make([]uint32, len(g.ids))
			r.buf = mask
		}
		r.poly(pts, 1)
	}
	if mask == nil {
		return
	}
	wide := g.w * g.ss
	share := 0.3 / float32(g.ss*g.ss)
	for y := r.y0 / g.ss; y < min(g.h, (r.y1+g.ss-1)/g.ss); y++ {
		for x := r.x0 / g.ss; x < min(g.w, (r.x1+g.ss-1)/g.ss); x++ {
			n := uint32(0)
			for j := range g.ss {
				for i := range g.ss {
					n += mask[(y*g.ss+j)*wide+x*g.ss+i]
				}
			}
			if n != 0 {
				over(img.Pix[y*img.Stride+4*x:][:4], rgb{255, 58, 40}, share*float32(n))
			}
		}
	}
}

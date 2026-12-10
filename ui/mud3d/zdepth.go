// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import "math"

// Depth-only pictures: where the surfaces of a model are, and how far away, with no shading and no outline. A
// scorer compares silhouettes and depths of many views, so this is the cheap path: no colours, no bands, no
// outline pass, and no back-face culling (a depth test decides what is seen). The camera and projection are those of
// the scorer's earlier buffer, so its scores hold.

const zNoDepth = -1e30

// ZDepth is one depth-only picture: for each pixel the nearest and the farthest depth of the surfaces drawn there, and
// (when the picture was made with ids) the group of the nearest surface. A depth is along the view direction, larger
// nearer the viewer. A ZDepth is reused between pictures: Depth takes one to fill, so drawing many views allocates
// nothing. It is not safe for two goroutines at once; each goroutine needs its own.
type ZDepth struct {
	W, H      int
	Near, Far []float32
	ID        []int32 // nil unless made with ids

	right, up, dir [3]float64
	sx, sy         float64 // pixels per model unit, across and down
	cx, cy         float64 // the pixel the origin lands on

	dx0, dy0, dx1, dy1 int // the box drawn on since the last Clear (dx0 > dx1 when nothing was)
	clean              bool
	px, py, pz         []float64 // scratch: projected vertices
}

// NewZDepth makes an empty picture of w by h pixels; ids asks for the group of each nearest surface.
func NewZDepth(w, h int, ids bool) *ZDepth {
	w, h = max(1, w), max(1, h)
	d := &ZDepth{W: w, H: h, Near: make([]float32, w*h), Far: make([]float32, w*h)}
	if ids {
		d.ID = make([]int32, w*h)
	}
	d.Clear()
	return d
}

// Clear empties the picture. Only the box drawn on since the last clear is reset.
func (d *ZDepth) Clear() {
	if !d.clean || len(d.Near) != d.W*d.H {
		for i := range d.Near {
			d.Near[i], d.Far[i] = zNoDepth, -zNoDepth
		}
		for i := range d.ID {
			d.ID[i] = -1
		}
		d.clean = true
		d.resetBox()
		return
	}
	for y := d.dy0; y <= d.dy1; y++ {
		o := y * d.W
		for i := o + d.dx0; i <= o+d.dx1; i++ {
			d.Near[i], d.Far[i] = zNoDepth, -zNoDepth
			if d.ID != nil {
				d.ID[i] = -1
			}
		}
	}
	d.resetBox()
}

func (d *ZDepth) resetBox() { d.dx0, d.dy0, d.dx1, d.dy1 = d.W, d.H, -1, -1 }

// setCamera points the picture at an azimuth and elevation (degrees, as ZOptions: 0, 0 sees the model from ahead).
func (d *ZDepth) setCamera(az, el float64) {
	a, e := az*math.Pi/180, el*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	d.right = [3]float64{sa, -ca, 0}
	d.up = [3]float64{-se * ca, -se * sa, ce}
	d.dir = [3]float64{ce * ca, ce * sa, se}
}

// setScale frames the model with half the frame at extent model units each way, origin centred.
func (d *ZDepth) setScale(extent, zoom float64) {
	if zoom <= 0 {
		zoom = 1
	}
	d.sx = float64(d.W) / (2 * extent) * zoom
	d.sy = float64(d.H) / (2 * extent) * zoom
	d.cx, d.cy = float64(d.W)/2, float64(d.H)/2
}

// project maps a model point to a pixel and its depth.
func (d *ZDepth) project(p [3]float64) (x, y, z float64) {
	x = d.cx + d.sx*dot3(p, d.right)
	y = d.cy - d.sy*dot3(p, d.up)
	z = dot3(p, d.dir)
	return
}

// SetView points the picture at an azimuth and elevation (degrees, as ZOptions) and frames it with half the frame at
// extent model units each way, origin centred. Tri uses this camera until the next SetView.
func (d *ZDepth) SetView(az, el, extent float64) {
	d.setCamera(az, el)
	d.setScale(extent, 1)
}

// Fill draws one triangle whose corners are in pixel coordinates with their depths. It is the one fill used for every
// depth picture, the reference triangles of the scorer included.
func (d *ZDepth) Fill(x0, y0, z0, x1, y1, z1, x2, y2, z2 float64, id int32) {
	minx := int(math.Floor(math.Min(x0, math.Min(x1, x2))))
	maxx := int(math.Ceil(math.Max(x0, math.Max(x1, x2))))
	miny := int(math.Floor(math.Min(y0, math.Min(y1, y2))))
	maxy := int(math.Ceil(math.Max(y0, math.Max(y1, y2))))
	minx, miny = max(minx, 0), max(miny, 0)
	maxx, maxy = min(maxx, d.W-1), min(maxy, d.H-1)
	den := (y1-y2)*(x0-x2) + (x2-x1)*(y0-y2)
	if math.Abs(den) < 1e-12 || minx > maxx || miny > maxy {
		return
	}
	d.dx0, d.dy0 = min(d.dx0, minx), min(d.dy0, miny)
	d.dx1, d.dy1 = max(d.dx1, maxx), max(d.dy1, maxy)
	// barycentrics are affine in the pixel: step them instead of dividing per pixel
	inv := 1 / den
	a0, b0 := (y1-y2)*inv, (x2-x1)*inv
	a1, b1 := (y2-y0)*inv, (x0-x2)*inv
	za := a0*z0 + a1*z1 - (a0+a1)*z2
	zb := b0*z0 + b1*z1 - (b0+b1)*z2
	zc := z2 - za*x2 - zb*y2
	for py := miny; py <= maxy; py++ {
		fy := float64(py) + 0.5
		l0 := a0*(float64(minx)+0.5-x2) + b0*(fy-y2)
		l1 := a1*(float64(minx)+0.5-x2) + b1*(fy-y2)
		row := py * d.W
		z := za*(float64(minx)+0.5) + zb*fy + zc
		for px := minx; px <= maxx; px++ {
			if l0 >= -1e-9 && l1 >= -1e-9 && 1-l0-l1 >= -1e-9 {
				zf := float32(z)
				i := row + px
				if zf > d.Near[i] {
					d.Near[i] = zf
					if d.ID != nil {
						d.ID[i] = id
					}
				}
				if zf < d.Far[i] {
					d.Far[i] = zf
				}
			}
			l0 += a0
			l1 += a1
			z += za
		}
	}
}

// Tri draws one triangle given in model units, through the picture's camera and scale.
func (d *ZDepth) Tri(a, b, c [3]float64, id int32) {
	x0, y0, z0 := d.project(a)
	x1, y1, z1 := d.project(b)
	x2, y2, z2 := d.project(c)
	d.Fill(x0, y0, z0, x1, y1, z1, x2, y2, z2, id)
}

// Mask is the silhouette: true where a surface was drawn.
func (d *ZDepth) Mask() []bool {
	m := make([]bool, len(d.Near))
	for i, z := range d.Near {
		m[i] = z > zNoDepth/2
	}
	return m
}

// Depth draws the model as a depth-only picture with the camera and framing of o (Az, El, Zoom; NoFit or Extent as
// in ZOptions) into dst, which is reused when it has the right size. dst nil makes one without ids. Glows and shading
// are not drawn. Safe to call from several goroutines on one renderer when each has its own dst.
func (r *ZRenderer) Depth(o ZOptions, dst *ZDepth) *ZDepth {
	W, H := max(1, o.W), max(1, o.H)
	if dst == nil || dst.W != W || dst.H != H {
		dst = NewZDepth(W, H, dst != nil && dst.ID != nil)
	}
	dst.setCamera(o.Az, o.El)
	if o.Extent > 0 {
		dst.setScale(o.Extent, o.Zoom)
	} else {
		f32 := func(v [3]float64) [3]float32 { return [3]float32{float32(v[0]), float32(v[1]), float32(v[2])} }
		fr := r.frame(o, W, H, f32(dst.right), f32(dst.up))
		dst.sx, dst.sy, dst.cx, dst.cy = float64(fr.s), float64(fr.s), float64(fr.cx), float64(fr.cy)
	}
	dst.Clear()
	m := r.m
	n := len(m.vx)
	if cap(dst.px) < n {
		dst.px, dst.py, dst.pz = make([]float64, n), make([]float64, n), make([]float64, n)
	}
	px, py, pz := dst.px[:n], dst.py[:n], dst.pz[:n]
	for v := 0; v < n; v++ {
		px[v], py[v], pz[v] = dst.project([3]float64{float64(m.vx[v]), float64(m.vy[v]), float64(m.vz[v])})
	}
	for t := 0; t < len(m.tri); t += 3 {
		c0, c1, c2 := m.cv[m.tri[t]], m.cv[m.tri[t+1]], m.cv[m.tri[t+2]]
		id := m.face[m.triFace[t/3]].grp
		dst.Fill(px[c0], py[c0], pz[c0], px[c1], py[c1], pz[c1], px[c2], py[c2], pz[c2], id)
	}
	return dst
}

func dot3(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

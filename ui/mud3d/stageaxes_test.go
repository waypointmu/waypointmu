// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"math"
	"testing"
)

// world is the model point p placed by the stage's axes: x forward, y starboard, z up in the model.
func world(cx, cy, cz [3]float32, p [3]float32) [3]float32 {
	var w [3]float32
	for i := 0; i < 3; i++ {
		w[i] = cx[i]*p[0] + cy[i]*p[1] + cz[i]*p[2]
	}
	return w
}

func near3(a [3]float32, b [3]float64) bool {
	for i := range a {
		if math.Abs(float64(a[i])-b[i]) > 1e-5 {
			return false
		}
	}
	return true
}

func TestStageStarboardIsHeadingMinus90(t *testing.T) {
	// a ship facing bearing 0 (+X): its starboard (+y) is bearing -90 (-Y), its nose +X, its top +Z
	cx, cy, cz := stageAxes(0, 0, 0)
	if got := world(cx, cy, cz, [3]float32{0, 1, 0}); !near3(got, [3]float64{0, -1, 0}) {
		t.Fatalf("starboard at heading 0 is %v, want (0,-1,0)", got)
	}
	if !near3(world(cx, cy, cz, [3]float32{1, 0, 0}), [3]float64{1, 0, 0}) {
		t.Fatal("nose is not +X")
	}
	if !near3(world(cx, cy, cz, [3]float32{0, 0, 1}), [3]float64{0, 0, 1}) {
		t.Fatal("top is not +Z")
	}
	// facing bearing 90 (+Y): starboard is bearing 0 (+X)
	cx, cy, cz = stageAxes(90, 0, 0)
	if got := world(cx, cy, cz, [3]float32{0, 1, 0}); !near3(got, [3]float64{1, 0, 0}) {
		t.Fatalf("starboard at heading 90 is %v, want (1,0,0)", got)
	}
}

func TestStageReflectionKeepsLighting(t *testing.T) {
	// the light and a normal take the same columns: their dot product is the world dot product
	cx, cy, cz := stageAxes(35, 12, -20)
	n := [3]float32{0.3, -0.6, 0.74}
	L := [3]float32{0.2, 0.5, 0.84}
	cols := [3][3]float32{cx, cy, cz}
	var wn, ln [3]float32
	for i := 0; i < 3; i++ {
		wn[i] = cx[i]*n[0] + cy[i]*n[1] + cz[i]*n[2]    // the normal in the world: R n
		ln[i] = dot3f(L, cols[i])                       // the light in the model: R^T L, as the scene does
	}
	var a, b float64
	for i := 0; i < 3; i++ {
		a += float64(wn[i] * L[i])
		b += float64(n[i] * ln[i])
	}
	if math.Abs(a-b) > 1e-5 {
		t.Fatalf("model-space light gives %v, world gives %v", b, a)
	}
}

func dot3f(a, b [3]float32) float32 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// boxInto appends an axis-aligned box to a model: 8 corners, 12 triangles, each with its outward face normal.
func boxInto(m *ZModel, lo, hi [3]float32) {
	base := int32(len(m.vx))
	for i := 0; i < 8; i++ {
		x, y, z := lo[0], lo[1], lo[2]
		if i&1 != 0 {
			x = hi[0]
		}
		if i&2 != 0 {
			y = hi[1]
		}
		if i&4 != 0 {
			z = hi[2]
		}
		m.vx = append(m.vx, x)
		m.vy = append(m.vy, y)
		m.vz = append(m.vz, z)
	}
	c := [3]float32{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2}
	tris := [12][3]int32{{0, 2, 1}, {1, 2, 3}, {4, 5, 6}, {5, 7, 6}, {0, 1, 4}, {1, 5, 4}, {2, 6, 3}, {3, 6, 7}, {0, 4, 2}, {2, 4, 6}, {1, 3, 5}, {3, 7, 5}}
	cos46 := float32(math.Cos(46 * math.Pi / 180))
	for _, t := range tris {
		a, b, cc := base+t[0], base+t[1], base+t[2]
		e1 := [3]float32{m.vx[b] - m.vx[a], m.vy[b] - m.vy[a], m.vz[b] - m.vz[a]}
		e2 := [3]float32{m.vx[cc] - m.vx[a], m.vy[cc] - m.vy[a], m.vz[cc] - m.vz[a]}
		n := [3]float32{e1[1]*e2[2] - e1[2]*e2[1], e1[2]*e2[0] - e1[0]*e2[2], e1[0]*e2[1] - e1[1]*e2[0]}
		mid := [3]float32{(m.vx[a] + m.vx[b] + m.vx[cc]) / 3 - c[0], (m.vy[a] + m.vy[b] + m.vy[cc]) / 3 - c[1], (m.vz[a] + m.vz[b] + m.vz[cc]) / 3 - c[2]}
		if n[0]*mid[0]+n[1]*mid[1]+n[2]*mid[2] < 0 {
			n = [3]float32{-n[0], -n[1], -n[2]}
		}
		l := float32(math.Sqrt(float64(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])))
		n = [3]float32{n[0] / l, n[1] / l, n[2] / l}
		m.face = append(m.face, zface{n: n, cos: cos46})
		first := int32(len(m.cv))
		m.cv = append(m.cv, a, b, cc)
		m.tri = append(m.tri, first, first+1, first+2)
		m.triFace = append(m.triFace, int32(len(m.face)-1))
	}
	m.Faces, m.Triangles = len(m.face), len(m.triFace)
}

// lopsidedModel is a long body along x (nose at +x) with a block on +y, the format's starboard.
func lopsidedModel(block bool) *ZModel {
	m := &ZModel{Name: "lopsided", Title: "Lopsided", Radius: 1, SizeM: 2, Zones: []string{"hull"}, slotName: []string{"hull"}, partZone: []int32{0}}
	boxInto(m, [3]float32{-1, -0.2, -0.2}, [3]float32{1, 0.2, 0.2})
	if block {
		boxInto(m, [3]float32{-0.3, 0.2, -0.2}, [3]float32{0.3, 0.9, 0.2})
	}
	m.rampsFor = func(string) ([]ramp, map[string]rgb) {
		return []ramp{{c: [3]rgb{{178, 154, 134}, {113, 98, 86}, {48, 42, 38}}, rim: rgb{20, 16, 14}}}, nil
	}
	return m
}

// meanX is the horizontal centre of the drawn pixels of a picture.
func meanX(img *image.NRGBA) float64 {
	var sum, n float64
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			i := img.PixOffset(x, y)
			if img.Pix[i] != skyR || img.Pix[i+1] != skyG || img.Pix[i+2] != skyB {
				sum += float64(x)
				n++
			}
		}
	}
	return sum / math.Max(n, 1)
}

// The starboard (+y) of a ship at heading 0 is on the right of the picture when seen from astern, so a block on +y
// shifts the drawn picture to the right of the same body without it.
func TestStageBlockOnStarboardIsOnTheRight(t *testing.T) {
	draw := func(block bool) float64 {
		s := NewZScene()
		idx := s.AddModel("lopsided", []*ZModel{lopsidedModel(block)}, 2)
		objs := NewZObjects(1)
		objs.N = 1
		objs.Model[0] = uint16(idx)
		objs.PX[0] = 6 // ahead of the camera, along +x: the ship's nose points at the camera's far side
		objs.Size[0] = 2
		cam := ZCamera{Heading: 0, Elevation: 0, FovDeg: 30}
		img := s.Render(nil, cam, nil, nil, objs, ZSceneOptions{W: 320, H: 240, Workers: 1})
		if drawn(img) < 200 {
			t.Fatalf("block=%v: the ship is not drawn (%d pixels)", block, drawn(img))
		}
		s.Close()
		return meanX(img)
	}
	without, with := draw(false), draw(true)
	if !(with > without+0.5) {
		t.Fatalf("a block on +y moved the picture from x %.2f to %.2f: it should move right (starboard)", without, with)
	}
}

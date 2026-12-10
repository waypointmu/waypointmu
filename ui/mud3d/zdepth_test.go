// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"sync"
	"testing"
)

// a unit cube as one triangle list in model units
func cubeTris() [][3][3]float64 {
	v := [8][3]float64{{-1, -1, -1}, {1, -1, -1}, {1, 1, -1}, {-1, 1, -1}, {-1, -1, 1}, {1, -1, 1}, {1, 1, 1}, {-1, 1, 1}}
	q := [6][4]int{{0, 1, 2, 3}, {4, 5, 6, 7}, {0, 1, 5, 4}, {2, 3, 7, 6}, {1, 2, 6, 5}, {0, 3, 7, 4}}
	var out [][3][3]float64
	for _, f := range q {
		out = append(out, [3][3]float64{v[f[0]], v[f[1]], v[f[2]]}, [3][3]float64{v[f[0]], v[f[2]], v[f[3]]})
	}
	return out
}

func TestDepthCubeFillsCentre(t *testing.T) {
	d := NewZDepth(64, 48, true)
	d.setCamera(0, 0)
	d.setScale(2, 1)
	for _, tr := range cubeTris() {
		d.Tri(tr[0], tr[1], tr[2], 7)
	}
	mask := d.Mask()
	if !mask[24*64+32] {
		t.Fatal("the centre of a cube seen from ahead is not drawn")
	}
	if mask[0] {
		t.Fatal("a corner outside the cube is drawn")
	}
	if d.ID[24*64+32] != 7 {
		t.Fatalf("id %d, want 7", d.ID[24*64+32])
	}
	if !(d.Near[24*64+32] > d.Far[24*64+32]-100) {
		t.Fatal("depth range is wrong")
	}
}

func TestDepthReuseClearsOnlyTheBox(t *testing.T) {
	d := NewZDepth(64, 48, false)
	d.setCamera(0, 0)
	d.setScale(2, 1)
	tris := cubeTris()
	for _, tr := range tris {
		d.Tri(tr[0], tr[1], tr[2], 0)
	}
	first := append([]bool(nil), d.Mask()...)
	d.Clear()
	for i, z := range d.Near {
		if z != zNoDepth {
			t.Fatalf("pixel %d not cleared", i)
		}
	}
	for _, tr := range tris {
		d.Tri(tr[0], tr[1], tr[2], 0)
	}
	for i, b := range d.Mask() {
		if b != first[i] {
			t.Fatalf("a reused picture differs at pixel %d", i)
		}
	}
}

func TestDepthRendererMatchesFreshPicture(t *testing.T) {
	m := loadZ(t, 0)
	r := NewZRenderer(m)
	o := ZOptions{W: 80, H: 60, Az: 38, El: 22, Extent: 0}
	a := r.Depth(o, nil)
	b := r.Depth(o, a) // reuse
	for i := range a.Near {
		if a.Near[i] != b.Near[i] || a.Far[i] != b.Far[i] {
			t.Fatalf("reuse changed pixel %d", i)
		}
	}
	none := 0
	for _, z := range a.Near {
		if z > zNoDepth/2 {
			none++
		}
	}
	if none == 0 {
		t.Fatal("the model draws nothing")
	}
}

func TestDepthConcurrentWithSeparatePictures(t *testing.T) {
	m := loadZ(t, 0)
	r := NewZRenderer(m)
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			d := NewZDepth(40, 30, false)
			for i := 0; i < 5; i++ {
				r.Depth(ZOptions{W: 40, H: 30, Az: float64(g*90 + i), El: 10, Extent: 3}, d)
			}
		}(g)
	}
	wg.Wait()
}

func TestDepthSetViewMatchesOptions(t *testing.T) {
	a := NewZDepth(48, 36, false)
	a.SetView(30, 15, 2)
	a.Tri([3]float64{-1, -1, 0}, [3]float64{1, -1, 0}, [3]float64{0, 1, 0}, 0)
	b := NewZDepth(48, 36, false)
	b.setCamera(30, 15)
	b.setScale(2, 1)
	b.Tri([3]float64{-1, -1, 0}, [3]float64{1, -1, 0}, [3]float64{0, 1, 0}, 0)
	for i := range a.Near {
		if a.Near[i] != b.Near[i] {
			t.Fatalf("pixel %d differs", i)
		}
	}
}

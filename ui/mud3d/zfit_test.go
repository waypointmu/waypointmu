// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"

	m3e "github.com/waypointmu/gmcpkg/mud3de"
)

var fitViews = [][2]float64{{90, 0}, {90, 90}, {0, 0}, {38, 22}, {180, 0}, {270, 30}, {45, -40}, {135, 60}, {0, 90}, {315, 10}}

// inside draws every view and fails when a pixel touches the edge of the frame.
func inside(t *testing.T, name string, z *ZModel) {
	t.Helper()
	r := NewZRenderer(z)
	for _, v := range fitViews {
		for _, size := range []image.Point{{800, 600}, {320, 320}} {
			img := r.Render(ZOptions{W: size.X, H: size.Y, Az: v[0], El: v[1], Workers: 1})
			b := img.Rect
			for x := b.Min.X; x < b.Max.X; x++ {
				if img.NRGBAAt(x, b.Min.Y).A != 0 || img.NRGBAAt(x, b.Max.Y-1).A != 0 {
					t.Errorf("%s: %v at %v touches the top or bottom", name, v, size)
					return
				}
			}
			for y := b.Min.Y; y < b.Max.Y; y++ {
				if img.NRGBAAt(b.Min.X, y).A != 0 || img.NRGBAAt(b.Max.X-1, y).A != 0 {
					t.Errorf("%s: %v at %v touches a side", name, v, size)
					return
				}
			}
		}
	}
}

// A tall model hung high and to one side of its origin stays in frame; a compact centred one is drawn as it always was.
func TestFraming(t *testing.T) {
	box := func(cx, cz, w, h float32) *ZModel {
		z := &ZModel{Radius: 1}
		for _, x := range []float32{cx - w, cx + w} {
			for _, y := range []float32{-w, w} {
				for _, zz := range []float32{cz - h, cz + h} {
					z.vx, z.vy, z.vz = append(z.vx, x), append(z.vy, y), append(z.vz, zz)
				}
			}
		}
		return z
	}
	r := NewZRenderer(box(0, 0, 0.4, 0.4))
	if f := r.frame(ZOptions{}, 800, 600, [3]float32{1, 0, 0}, [3]float32{0, 0, 1}); f.s != 368 || f.cx != 400 || f.cy != 300 {
		t.Errorf("a model that fits moved: %+v", f)
	}
	tall := box(0.3, 0.5, 0.1, 1.2)
	f := NewZRenderer(tall).frame(ZOptions{}, 800, 600, [3]float32{1, 0, 0}, [3]float32{0, 0, 1})
	for i := range tall.vx {
		x, y := f.cx+f.s*tall.vx[i], f.cy-f.s*tall.vz[i]
		if x < 8 || y < 8 || x > 792 || y > 592 {
			t.Fatalf("corner %d outside: %v %v", i, x, y)
		}
	}
	if mid := f.cy - f.s*0.5; math.Abs(float64(mid)-300) > 1 {
		t.Errorf("an overflowing model is not centred: middle at %v", mid)
	}
}

// Every model of a project, at the baked views and some others. Set MUD3D_FIT_MODELS to directories of .mud3de files.
func TestFramingOfModels(t *testing.T) {
	dirs := os.Getenv("MUD3D_FIT_MODELS")
	if dirs == "" {
		t.Skip("MUD3D_FIT_MODELS not set")
	}
	n := 0
	for _, dir := range filepath.SplitList(dirs) {
		files, _ := filepath.Glob(filepath.Join(dir, "*.mud3de"))
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := m3e.Parse(data)
			if err != nil || doc.Body != nil {
				continue
			}
			for level := range m3e.Levels {
				mesh, err := doc.Tessellate(level)
				if err != nil {
					t.Errorf("%s level %d: %v", file, level, err)
					continue
				}
				inside(t, filepath.Base(file), ZFromMesh(mesh))
			}
			n++
		}
	}
	t.Logf("%d models", n)
	if n == 0 {
		t.Fatal("no models found")
	}
}

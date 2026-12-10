// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	m3e "github.com/waypointmu/gmcpkg/mud3de"
)

func loadZ(t testing.TB, lod int) *ZModel {
	t.Helper()
	b, err := os.ReadFile("testdata/dderidex.mud3de")
	if err != nil {
		t.Fatal(err)
	}
	d, err := m3e.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := d.Tessellate(lod)
	if err != nil {
		t.Fatal(err)
	}
	return ZFromMesh(mesh)
}

func savePNG(t testing.TB, name string, img image.Image) {
	dir := os.Getenv("MUD3D_OUT")
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Draw the D'deridex from four sides at each level and keep the pictures when MUD3D_OUT is set.
func TestZRenderPictures(t *testing.T) {
	for lod := 0; lod < 4; lod++ {
		m := loadZ(t, lod)
		r := NewZRenderer(m)
		for _, v := range []struct {
			name   string
			az, el float64
		}{{"front", 0, 0}, {"side", 90, 0}, {"top", 90, 90}, {"tq", 38, 26}} {
			for _, aa := range []bool{false, true} {
				img := r.Render(ZOptions{W: 700, H: 500, Az: v.az, El: v.el, Creases: true, AA: aa})
				n := 0
				for i := 3; i < len(img.Pix); i += 4 {
					if img.Pix[i] != 0 {
						n++
					}
				}
				if n < 5000 {
					t.Errorf("level %d %s: only %d pixels drawn", lod, v.name, n)
				}
				suffix := ""
				if aa {
					suffix = "-aa"
				}
				savePNG(t, "dderidex-lod"+string(rune('0'+lod))+"-"+v.name+suffix+".png", img)
			}
		}
	}
}

func hashOf(img *image.NRGBA) string {
	h := sha256.Sum256(img.Pix)
	return hex.EncodeToString(h[:8])
}

func BenchmarkZRender(b *testing.B) {
	for _, lod := range []int{0, 2, 3} {
		m := loadZ(b, lod)
		for _, c := range []struct {
			name    string
			aa      bool
			workers int
		}{{"1x", false, 1}, {"1x-4", false, 4}, {"aa", true, 1}, {"aa-4", true, 4}} {
			b.Run(string(rune('0'+lod))+"/"+c.name, func(b *testing.B) {
				r := NewZRenderer(m)
				o := ZOptions{W: 700, H: 500, Az: 38, El: 26, Creases: true, AA: c.aa, Workers: c.workers}
				r.Render(o)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					r.Render(o)
				}
			})
		}
	}
	_ = time.Now
}

// A picture matches its golden file when almost every pixel does: float rounding differs a little between machines.
func sameImage(a, b *image.NRGBA) (diff int, ok bool) {
	if a.Rect != b.Rect {
		return -1, false
	}
	for i := 0; i < len(a.Pix); i += 4 {
		d := 0
		for k := 0; k < 4; k++ {
			x := int(a.Pix[i+k]) - int(b.Pix[i+k])
			if x < 0 {
				x = -x
			}
			d = max(d, x)
		}
		if d > 12 {
			diff++
		}
	}
	return diff, diff*500 < len(a.Pix)/4 // under 0.2% of the pixels
}

func TestZGolden(t *testing.T) {
	m := loadZ(t, 2)
	r := NewZRenderer(m)
	for _, v := range []struct {
		name   string
		az, el float64
	}{{"front", 0, 0}, {"side", 90, 0}, {"top", 90, 90}, {"tq", 38, 26}} {
		img := r.Render(ZOptions{W: 350, H: 250, Az: v.az, El: v.el, Creases: true})
		path := filepath.Join("testdata", "dderidex-lod2-"+v.name+".png")
		if os.Getenv("MUD3D_UPDATE") != "" {
			var buf bytes.Buffer
			png.Encode(&buf, img)
			if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		g, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		want := image.NewNRGBA(g.Bounds())
		for y := 0; y < g.Bounds().Dy(); y++ {
			for x := 0; x < g.Bounds().Dx(); x++ {
				want.Set(x, y, g.At(x, y))
			}
		}
		if d, ok := sameImage(img, want); !ok {
			t.Errorf("%s: %d pixels differ from %s", v.name, d, path)
		}
	}
}

// The same renderer draws a version 1 model: its polygons, cut for a draw order, still draw right in a depth buffer.
func TestZDrawsVersion1(t *testing.T) {
	b, err := os.ReadFile("testdata/ship.mud3d")
	if err != nil {
		t.Skip("no version 1 test ship")
	}
	src, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	m := ZFromModel(src)
	if m.Faces == 0 || m.Triangles == 0 {
		t.Fatalf("no polygons: %d %d", m.Faces, m.Triangles)
	}
	img := NewZRenderer(m).Render(ZOptions{W: 300, H: 200, Az: 38, El: 26, Creases: true})
	n := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			n++
		}
	}
	if n < 2000 {
		t.Errorf("only %d pixels drawn", n)
	}
	savePNG(t, "ship-v1-zbuf.png", img)
}

// Damage turns the zone red, a palette swaps colours, and the drawing is identical from one call to the next.
func TestZOptions(t *testing.T) {
	m := loadZ(t, 1)
	r := NewZRenderer(m)
	base := ZOptions{W: 200, H: 140, Az: 38, El: 26}
	a, b := r.Render(base), r.Render(base)
	if hashOf(a) != hashOf(b) {
		t.Error("two drawings of the same view differ")
	}
	hurt := base
	hurt.Damage = []string{"starboard_nacelle", "bridge"}
	if hashOf(r.Render(hurt)) == hashOf(a) {
		t.Error("damage changed nothing")
	}
	pal := base
	pal.Palette = "accord"
	if hashOf(r.Render(pal)) == hashOf(a) {
		t.Error("a palette changed nothing")
	}
	off := base
	off.Outline = OutlineOff
	if hashOf(r.Render(off)) == hashOf(a) {
		t.Error("switching the outline off changed nothing")
	}
	par := base
	par.Workers = 4
	if hashOf(r.Render(par)) != hashOf(a) {
		t.Error("drawing on four goroutines differs from drawing on one")
	}
	if len(m.Palettes) < 5 {
		t.Errorf("palettes %v", m.Palettes)
	}
}

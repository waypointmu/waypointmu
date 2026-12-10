// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	m3e "github.com/waypointmu/gmcpkg/mud3de"
)

// sceneFixture is the scene of the WebGL lab: three ships (the two D'deridex and the cow) and a rock.
func sceneFixture(tb testing.TB) (*ZScene, []int, int) {
	tb.Helper()
	s := NewZScene()
	var ships []int
	for _, f := range []string{"dderidex", "dderidex2", "fatcow"} {
		b, err := os.ReadFile("testdata/" + f + ".mud3de")
		if err != nil {
			tb.Fatal(err)
		}
		d, err := m3e.Parse(b)
		if err != nil {
			tb.Fatal(err)
		}
		var lv []*ZModel
		for l := range 4 {
			mesh, err := d.Tessellate(l)
			if err != nil {
				tb.Fatal(err)
			}
			lv = append(lv, ZFromMesh(mesh))
		}
		ships = append(ships, s.AddModel(f, lv, 0))
	}
	rock := s.AddModel("rock", []*ZModel{RockZModel(5)}, 100)
	return s, ships, rock
}

func sceneHash(img *image.NRGBA) string {
	h := sha256.Sum256(img.Pix)
	return hex.EncodeToString(h[:8])
}

func savePNGTo(tb testing.TB, name string, img image.Image) {
	dir := os.Getenv("MUD3D_OUT")
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		tb.Fatal(err)
	}
}

func drawn(img *image.NRGBA) int {
	n := 0
	bg := [3]uint8{skyR, skyG, skyB}
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != bg[0] || img.Pix[i+1] != bg[1] || img.Pix[i+2] != bg[2] {
			n++
		}
	}
	return n
}

// A small scene draws something, and draws the same bytes whatever the number of goroutines.
func TestZSceneDeterministic(t *testing.T) {
	s, ships, rock := sceneFixture(t)
	f := NewZFleet(s, ships, rock, 12, 200, 6, 7, true)
	f.Freeze(10, 4, 0)
	var ref string
	for _, w := range []int{1, 2, 4, 8, 16} {
		for _, aa := range []int{0, 1} {
			img := s.Render(nil, f.Cam, f.Star, f.Planet, f.Objects, ZSceneOptions{W: 640, H: 360, Outline: true, AA: aa, Stars: true, Workers: w})
			if n := drawn(img); n < 3000 {
				t.Fatalf("workers %d aa %d: only %d pixels drawn", w, aa, n)
			}
			if aa == 0 {
				if ref == "" {
					ref = sceneHash(img)
				} else if h := sceneHash(img); h != ref {
					t.Errorf("workers %d drew %s, one goroutine drew %s", w, h, ref)
				}
			}
		}
	}
	t.Logf("scene hash %s", ref)
	if ref != zsceneGolden {
		t.Errorf("the small scene draws %s, the golden picture is %s (regenerate it on purpose if the drawing changed)", ref, zsceneGolden)
	}
	s.Close()
}

// the hash of the small scene of TestZSceneDeterministic (12 ships, 200 rocks, a planet, 640x360, no antialiasing)
const zsceneGolden = "e342703bd94f1170"

// The impostor cache draws something too, and the same thing twice.
func TestZSceneImpostors(t *testing.T) {
	s, ships, rock := sceneFixture(t)
	f := NewZFleet(s, ships, rock, 40, 0, 0, 7, false)
	f.Freeze(0, 0, 0)
	o := ZSceneOptions{W: 800, H: 450, Outline: true, Stars: true, Impostors: true, Workers: 4}
	a := sceneHash(s.Render(nil, f.Cam, f.Star, nil, f.Objects, o))
	if s.Stats.Impostors == 0 {
		t.Fatalf("no impostor was drawn: %+v", s.Stats)
	}
	if s.Stats.ImpMisses == 0 {
		t.Errorf("the first frame has no misses: %+v", s.Stats)
	}
	b := sceneHash(s.Render(nil, f.Cam, f.Star, nil, f.Objects, o))
	if a != b || s.Stats.ImpMisses != 0 {
		t.Errorf("the second frame differs (%s, %s) or missed %d", a, b, s.Stats.ImpMisses)
	}
	s.Close()
}

// A frame allocates (almost) nothing.
func TestZSceneAllocs(t *testing.T) {
	s, ships, rock := sceneFixture(t)
	f := NewZFleet(s, ships, rock, 50, 800, 0, 7, true)
	o := ZSceneOptions{W: 640, H: 360, Outline: true, AA: 1, Stars: true, Workers: 4}
	dst := s.Render(nil, f.Cam, f.Star, f.Planet, f.Objects, o)
	for range 5 {
		f.Step(1.0 / 60)
		s.Render(dst, f.Cam, f.Star, f.Planet, f.Objects, o)
	}
	n := testing.AllocsPerRun(20, func() {
		f.Step(1.0 / 60)
		s.Render(dst, f.Cam, f.Star, f.Planet, f.Objects, o)
	})
	t.Logf("allocations per frame: %.1f", n)
	if n > 40 {
		t.Errorf("%.0f allocations in a frame", n)
	}
	s.Close()
}

// Pictures of the scene, kept when MUD3D_OUT is set: the frame of the WebGL lab (50 ships, 800 rocks, 1280x720).
func TestZScenePictures(t *testing.T) {
	if os.Getenv("MUD3D_OUT") == "" {
		t.Skip("MUD3D_OUT is not set")
	}
	s, ships, rock := sceneFixture(t)
	for _, c := range []struct {
		name         string
		ships, rocks int
		near         int
		imp          bool
		scale        float64
		aa           int
		heading      float64
	}{{"stage-planet", 20, 800, 0, false, 1, 2, -27}, {"stage-50", 50, 800, 0, false, 1, 1, 30}, {"stage-50-imp", 50, 800, 0, true, 1, 1, 30}, {"stage-10near", 10, 800, 10, false, 1, 1, 30}, {"stage-200", 200, 800, 0, false, 1, 1, 30}, {"stage-50-half", 50, 800, 0, true, 0.5, 1, 30}, {"stage-50-ss", 50, 800, 0, false, 1, 2, 30}} {
		f := NewZFleet(s, ships, rock, c.ships, c.rocks, c.near, 7, true)
		f.Freeze(c.heading, 6, 0)
		img := s.Render(nil, f.Cam, f.Star, f.Planet, f.Objects, ZSceneOptions{W: 1280, H: 720, Scale: c.scale, Outline: true, AA: c.aa, Stars: true, Impostors: c.imp})
		savePNGTo(t, c.name+".png", img)
		t.Logf("%s: %+v", c.name, s.Stats)
	}
	s.Close()
}

type benchRow struct {
	Name                                        string
	Ships, W, H                                 int
	Scale                                       float64
	AA, Workers                                 int
	Imp                                         bool
	Ms, Fps                                     float64
	Clear, Objects, Setup, Raster, Outline, AAm float64
	Resolve                                     float64
	Allocs, KB, HeapMB                          float64
	Meshes, Dots, Imps, Culled, Tris            int
	Levels                                      [4]int
}

// TestZSceneBench measures the scenes of the WebGL lab on the CPU. MUD3D_STAGE_BENCH=<file.json> runs it and writes
// the rows; it takes a few minutes.
func TestZSceneBench(t *testing.T) {
	out := os.Getenv("MUD3D_STAGE_BENCH")
	if out == "" {
		t.Skip("MUD3D_STAGE_BENCH is not set")
	}
	s, ships, rock := sceneFixture(t)
	var rows []benchRow
	type cfg struct {
		ships, near, W, H int
		scale             float64
		aa, workers       int
		imp               bool
	}
	var cfgs []cfg
	all := runtime.NumCPU()
	for _, sz := range [][2]int{{1280, 720}, {2200, 1600}} {
		for _, n := range [][2]int{{10, 10}, {50, 0}, {200, 0}, {500, 0}} {
			for _, aa := range []int{0, 1} {
				cfgs = append(cfgs, cfg{n[0], n[1], sz[0], sz[1], 1, aa, all, false})
			}
		}
	}
	// the scales, the goroutines and the cache, on 50 ships and on 200
	for _, sz := range [][2]int{{1280, 720}, {2200, 1600}} {
		for _, n := range []int{50, 200} {
			for _, sc := range []float64{1, 0.75, 0.5} {
				for _, imp := range []bool{false, true} {
					cfgs = append(cfgs, cfg{n, 0, sz[0], sz[1], sc, 1, all, imp})
				}
			}
			for _, w := range []int{1, 2, 4, 8, all} {
				cfgs = append(cfgs, cfg{n, 0, sz[0], sz[1], 1, 1, w, false})
				cfgs = append(cfgs, cfg{n, 0, sz[0], sz[1], 0.5, 1, w, true})
			}
		}
	}
	// the GPU's own way of antialiasing, for the comparison
	for _, sz := range [][2]int{{1280, 720}} {
		for _, n := range []int{10, 50, 200} {
			cfgs = append(cfgs, cfg{n, map[bool]int{true: n}[n == 10], sz[0], sz[1], 1, 2, all, false})
		}
	}
	seen := map[cfg]bool{}
	for _, c := range cfgs {
		if seen[c] {
			continue
		}
		seen[c] = true
		f := NewZFleet(s, ships, rock, c.ships, 800, c.near, 7, true)
		o := ZSceneOptions{W: c.W, H: c.H, Scale: c.scale, Outline: true, AA: c.aa, Stars: true, Impostors: c.imp, Workers: c.workers}
		dst := s.Render(nil, f.Cam, f.Star, f.Planet, f.Objects, o)
		for range 20 {
			f.Step(1.0 / 60)
			s.Render(dst, f.Cam, f.Star, f.Planet, f.Objects, o)
		}
		var ms runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&ms)
		m0, b0 := ms.Mallocs, ms.TotalAlloc
		var tot, cl, ob, su, ra, ou, aaT, re time.Duration
		const frames = 100
		for range frames {
			f.Step(1.0 / 60)
			t0 := time.Now()
			s.Render(dst, f.Cam, f.Star, f.Planet, f.Objects, o)
			tot += time.Since(t0)
			st := s.Stats
			cl, ob, su, ra, ou, aaT, re = cl+st.Clear, ob+st.Objects, su+st.Setup, ra+st.Raster, ou+st.Outline, aaT+st.AA, re+st.Resolve
		}
		runtime.ReadMemStats(&ms)
		allocN, allocB := ms.Mallocs-m0, ms.TotalAlloc-b0
		runtime.GC()
		runtime.ReadMemStats(&ms)
		heapMB := float64(ms.HeapAlloc) / (1 << 20)
		per := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 / frames }
		r := benchRow{Ships: c.ships, W: c.W, H: c.H, Scale: c.scale, AA: c.aa, Workers: c.workers, Imp: c.imp,
			Ms: per(tot), Clear: per(cl), Objects: per(ob), Setup: per(su), Raster: per(ra), Outline: per(ou), AAm: per(aaT), Resolve: per(re),
			Allocs: float64(allocN) / frames, KB: float64(allocB) / 1024 / frames, HeapMB: heapMB,
			Meshes: s.Stats.Meshes, Dots: s.Stats.Dots, Imps: s.Stats.Impostors, Culled: s.Stats.Culled, Tris: s.Stats.Triangles, Levels: s.Stats.PerLevel}
		r.Fps = 1000 / r.Ms
		r.Name = fmt.Sprintf("%d ships %dx%d scale %.2g aa %d workers %d imp %v", c.ships, c.W, c.H, c.scale, c.aa, c.workers, c.imp)
		rows = append(rows, r)
		t.Logf("%-60s %7.2f ms %6.1f fps  (clear %.2f obj %.2f setup %.2f raster %.2f outline %.2f aa %.2f resolve %.2f) allocs %.0f", r.Name, r.Ms, r.Fps, r.Clear, r.Objects, r.Setup, r.Raster, r.Outline, r.AAm, r.Resolve, r.Allocs)
	}
	b, _ := json.MarshalIndent(rows, "", " ")
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
	s.Close()
}

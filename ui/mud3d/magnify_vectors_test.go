// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

type magFovCase struct {
	Base float64 `json:"base"`
	Mag  float64 `json:"mag"`
	Fov  float64 `json:"fov"`
}

type autoMagCase struct {
	Size     float64 `json:"size"`
	Distance float64 `json:"distance"`
	Want     float64 `json:"want"`
	Current  float64 `json:"current"`
	Mag      float64 `json:"mag"` // expected, with the engine's 17 steps
}

type apparentCase struct {
	W    float64  `json:"w"`
	Size float64  `json:"size"`
	Dist float64  `json:"distance"`
	Fov  float64  `json:"fov"`
	Px   *float64 `json:"px"`
}

type magnifyFile struct {
	MagFov      []magFovCase   `json:"mag_fov"`
	AutoMag     []autoMagCase  `json:"auto_mag"`
	ApparentPx  []apparentCase `json:"apparent_px"`
}

func magnifyCases() magnifyFile {
	var f magnifyFile
	for _, base := range []float64{90, 60} {
		for _, m := range []float64{0.5, 1, 2, 3, 10, 100, 1e4, 1e6, 1e8} {
			f.MagFov = append(f.MagFov, magFovCase{Base: base, Mag: m, Fov: MagFov(base, m)})
		}
	}
	// the target fills a quarter of the width: the wanted step is 2*d*0.25/size, for near and far contacts
	for _, c := range []struct{ size, dist, cur float64 }{
		{100, 800, 0}, {100, 1e5, 0}, {100, 1e12, 0}, {50, 3e4, 0}, {1e7, 1e11, 0}, {1e7, 1e11, 3e5},
		{100, 0, 0}, {0, 1e4, 0}, {100, 800, 300}, {100, 2000, 1}, {2000, 9e3, 30},
	} {
		f.AutoMag = append(f.AutoMag, autoMagCase{Size: c.size, Distance: c.dist, Want: 0.25, Current: c.cur,
			Mag: AutoMag(c.size, c.dist, 0.25, nil, c.cur)})
	}
	for _, c := range []struct{ w, size, dist, fov float64 }{
		{800, 100, 1000, 90}, {800, 1e7, 1e11, MagFov(90, 1e6)}, {800, 1e7, 1e11, MagFov(90, 1e8)},
		{1024, 10, 5e4, 90}, {640, 3e6, 4e5, 53.13}, {800, 100, 0, 90}, {800, 100, -5, 90},
	} {
		f.ApparentPx = append(f.ApparentPx, apparentCase{W: c.w, Size: c.size, Dist: c.dist, Fov: c.fov, Px: fp(ApparentPx(c.w, c.size, c.dist, c.fov))})
	}
	return f
}

// TestMagnifyVectors checks MagFov, AutoMag (the engine's 17 steps) and ApparentPx against testdata/magnify_vectors.json.
// CONFORMANCE_WRITE=1 rewrites the file from the code.
func TestMagnifyVectors(t *testing.T) {
	const path = "testdata/magnify_vectors.json"
	got := magnifyCases()
	if os.Getenv(conformanceWrite) != "" {
		b, _ := json.MarshalIndent(got, "", " ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want magnifyFile
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if len(want.MagFov) != len(got.MagFov) || len(want.AutoMag) != len(got.AutoMag) || len(want.ApparentPx) != len(got.ApparentPx) {
		t.Fatalf("case counts differ from the file: mag_fov %d/%d auto_mag %d/%d apparent_px %d/%d",
			len(got.MagFov), len(want.MagFov), len(got.AutoMag), len(want.AutoMag), len(got.ApparentPx), len(want.ApparentPx))
	}
	for i, w := range want.MagFov {
		if math.Abs(got.MagFov[i].Fov-w.Fov) > magTol*math.Max(1, w.Fov) {
			t.Errorf("mag_fov base %v mag %v: %v, the file says %v", w.Base, w.Mag, got.MagFov[i].Fov, w.Fov)
		}
	}
	for i, w := range want.AutoMag {
		if got.AutoMag[i].Mag != w.Mag {
			t.Errorf("auto_mag size %v distance %v current %v: %v, the file says %v", w.Size, w.Distance, w.Current, got.AutoMag[i].Mag, w.Mag)
		}
		// every answer is one of the engine's steps
		found := false
		for _, s := range MagSteps {
			found = found || s == got.AutoMag[i].Mag
		}
		if !found {
			t.Errorf("auto_mag %v is not one of the engine's steps", got.AutoMag[i].Mag)
		}
	}
	for i, w := range want.ApparentPx {
		checkNum(t, "apparent_px", "px", valueOrNaN(got.ApparentPx[i].Px), w.Px, magTol)
	}
}

// valueOrNaN is the number, or NaN for null (infinite, at no distance).
func valueOrNaN(p *float64) float64 {
	if p == nil {
		return math.NaN()
	}
	return *p
}

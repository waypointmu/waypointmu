// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
	"testing"
)

func TestMagFov(t *testing.T) {
	if got := MagFov(90, 1); math.Abs(got-90) > 1e-9 {
		t.Fatalf("mag 1: %v", got)
	}
	if got := MagFov(90, 2); math.Abs(got-53.13) > 0.01 {
		t.Fatalf("mag 2: %v, want 53.13", got)
	}
	if math.Abs(MagFov(90, 0.5)-90) > 1e-9 {
		t.Fatal("a magnification below 1 is taken as 1")
	}
}

func TestAutoMagFillsAFraction(t *testing.T) {
	// a 100 m ship at 800 m: the wanted magnification is 2*800*0.25/100 = 4, nearest step in ratio is 3 or 5
	m := AutoMag(100, 800, 0.25, nil, 0)
	if m != 3 && m != 5 {
		t.Fatalf("mag %v for a ship at 800 m", m)
	}
	// far away: the largest step, the view zooms to keep it in sight
	if m := AutoMag(100, 1e12, 0.25, nil, 0); m != 1e8 {
		t.Fatalf("far ship: mag %v", m)
	}
	// on top of the ship: the widest view
	if m := AutoMag(100, 0, 0.25, nil, 0); m != 1 {
		t.Fatalf("overlapping: mag %v", m)
	}
}

func TestAutoMagHysteresis(t *testing.T) {
	first := AutoMag(100, 800, 0.25, nil, 0)
	// a small change of range keeps the magnification in use
	if got := AutoMag(100, 820, 0.25, nil, first); got != first {
		t.Fatalf("flicker: %v became %v", first, got)
	}
	// a large change moves it
	if got := AutoMag(100, 3000, 0.25, nil, first); got == first {
		t.Fatalf("no change at 3000 m: still %v", got)
	}
}

func TestApparentPx(t *testing.T) {
	// 100 m at 1000 m on an 800 px wide picture with a 90 degree field: 800*0.1/2 = 40 px
	if got := ApparentPx(800, 100, 1000, 90); math.Abs(got-40) > 1e-9 {
		t.Fatalf("%v px, want 40", got)
	}
	if !math.IsInf(ApparentPx(800, 100, 0, 90), 1) {
		t.Fatal("distance 0 is not infinite")
	}
	// magnifying by 2 doubles the apparent size
	a := ApparentPx(800, 100, 1000, MagFov(90, 1))
	b := ApparentPx(800, 100, 1000, MagFov(90, 2))
	if math.Abs(b/a-2) > 0.01 {
		t.Fatalf("magnification 2 gives %v times the size, want 2", b/a)
	}
}

// At the engine's largest step the field is about a millionth of a degree: no NaN, no infinity, and the value
// still scales as the magnification does.
func TestMagnificationAtTheTopStep(t *testing.T) {
	top := MagSteps[len(MagSteps)-1]
	if top != 1e8 {
		t.Fatalf("top step %v", top)
	}
	f := MagFov(90, top)
	if !(f > 0 && f < 1e-5) || math.IsNaN(f) {
		t.Fatalf("fov at 1e8: %v", f)
	}
	px := ApparentPx(800, 100, 1000, f)
	if math.IsNaN(px) || math.IsInf(px, 0) || px <= 0 {
		t.Fatalf("apparent px at 1e8: %v", px)
	}
	// the apparent size grows by the magnification: 1e8 times the plain view
	if r := px / ApparentPx(800, 100, 1000, 90); math.Abs(r/1e8-1) > 1e-6 {
		t.Fatalf("1e8 gives %v times the size", r)
	}
	if m := AutoMag(100, 1e6, 0.25, nil, 0); m < 1 || m > top || math.IsNaN(m) {
		t.Fatalf("auto at 1e6 m: %v", m)
	}
}

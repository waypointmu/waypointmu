// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
	"testing"
)

func TestNoiseBasics(t *testing.T) {
	// the same point and seed always gives the same value, and the noise is zero on the lattice
	if gnoise(3, 4, 5, 9) != 0 || gnoise(-2, 7, 1, 3) != 0 {
		t.Error("gradient noise is zero at the lattice points")
	}
	a, b := gnoise(0.37, 1.91, -2.2, 5), gnoise(0.37, 1.91, -2.2, 5)
	if a != b || a == 0 {
		t.Error(a, b)
	}
	var lo, hi float32 = 9, -9
	for i := 0; i < 4000; i++ {
		x, y, z := float32(i)*0.0371-30, float32(i%97)*0.113, float32(i%53)*0.217-4
		v := fbm(x, y, z, 7, 5, 0.5)
		lo, hi = min(lo, v), max(hi, v)
		if math.IsNaN(float64(v)) {
			t.Fatal("NaN")
		}
	}
	if lo < -1.6 || hi > 1.6 || hi-lo < 1.0 {
		t.Errorf("fbm range %g..%g", lo, hi)
	}
	// different seeds differ
	if gnoise(0.5, 0.5, 0.5, 1) == gnoise(0.5, 0.5, 0.5, 2) && gnoise(1.3, 0.2, 0.9, 1) == gnoise(1.3, 0.2, 0.9, 2) {
		t.Error("the seed changes nothing")
	}
}

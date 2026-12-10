// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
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

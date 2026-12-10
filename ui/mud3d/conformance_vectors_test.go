// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// The placement and magnification conformance files (testdata/placement_vectors.json, magnify_vectors.json) are the
// engine's answers that the TypeScript side of wp-mudart-render must agree with (SPEC section 10). Inventory: sizes and
// distances are invented. Regenerate only on purpose: CONFORMANCE_WRITE=1 go test -run Conformance.

const conformanceWrite = "CONFORMANCE_WRITE"

// Tolerances: relative for positions and sizes, exact for markers and for null (behind the viewer, or at no distance).
const (
	placeTol = 1e-9
	magTol   = 1e-9
)

type placeCase struct {
	Name     string     `json:"name"`
	Own      [3]float64 `json:"own"`      // bearing, mark, roll of the own ship
	Contact  [2]float64 `json:"contact"`  // absolute bearing, mark
	Distance float64    `json:"distance"` // metres
	Size     float64    `json:"size"`     // metres (diameter)
	Mag      float64    `json:"mag"`
	// expected, from Scene.Place on a 800x600 picture with a 90 degree field
	Behind bool     `json:"behind"` // true: no screen position (depth <= 0); x, y are null
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
	Px     *float64 `json:"px"` // null: infinite (distance 0 or less)
	Marker bool     `json:"marker"`
}

func placeCases() []placeCase {
	own := [][3]float64{{0, 0, 0}, {90, 0, 0}, {350, 5, 2}, {10, -20, -30}}
	type c struct {
		name string
		cb   float64 // the contact's bearing relative to own's nose
		cm   float64 // its mark
		dist float64
		size float64
		mag  float64
	}
	var contacts []c
	// the usual range at the plain view: ahead, port, starboard, above, below and astern
	for _, rel := range []c{{"ahead", 0, 0, 1e4, 200, 1}, {"port", 90, 0, 1e4, 200, 1}, {"starboard", -90, 0, 1e4, 200, 1},
		{"above", 0, 60, 1e4, 200, 1}, {"below", 0, -60, 1e4, 200, 1}, {"astern", 180, 0, 1e4, 200, 1}} {
		contacts = append(contacts, rel)
	}
	// distances from 1 km to 1e11 m, and magnifications 100 and 1e6
	contacts = append(contacts,
		c{"near-1e3", 20, 10, 1e3, 50, 1},
		c{"mid-1e6-mag100", -30, 5, 1e6, 500, 100},
		c{"far-1e11-mag1e6", 0, 0, 1e11, 1e7, 1e6},
		c{"far-1e11-port-mag1e6", 90, 0, 1e11, 1e7, 1e6},
		c{"marker-under-4px", 0, 0, 1e9, 10, 1},
		c{"no-size-far", 0, 0, 1e9, 0, 1},
	)
	var out []placeCase
	for oi, o := range own {
		for _, k := range contacts {
			out = append(out, placeCase{
				Name: string(rune('a'+oi)) + "/" + k.name,
				Own:  o,
				// the contact's absolute bearing: relative to the own nose (the engine's relative bearings run port 90)
				Contact:  [2]float64{wrap360(o[0] + k.cb), k.cm},
				Distance: k.dist, Size: k.size, Mag: k.mag,
			})
		}
	}
	return out
}

// placeOf is Scene.Place for one case, with the view set by CameraFor from the own ship (forward mode).
func conformancePlace(c placeCase) Placed {
	v, _ := CameraFor(CamForward, CamOwn{Bearing: c.Own[0], Mark: c.Own[1], Roll: c.Own[2]}, CamContact{})
	s := NewScene("conf", 90)
	s.View = SceneView{Bearing: v.Bearing, Mark: v.Mark, Roll: v.Roll, FovH: 90, Mag: c.Mag}
	s.Contacts["k"] = &SceneContact{Bearing: c.Contact[0], Mark: c.Contact[1], DistanceM: c.Distance, SizeM: c.Size}
	for _, p := range s.Place(800, 600) {
		if p.Key == "k" {
			return p
		}
	}
	return Placed{}
}

func fp(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func TestPlacementVectors(t *testing.T) {
	const path = "testdata/placement_vectors.json"
	cases := placeCases()
	if os.Getenv(conformanceWrite) != "" {
		for i := range cases {
			p := conformancePlace(cases[i])
			cases[i].Behind = p.Depth <= 0
			cases[i].X, cases[i].Y = fp(p.X), fp(p.Y)
			if cases[i].Behind {
				cases[i].X, cases[i].Y = nil, nil
			}
			cases[i].Px = fp(p.Px)
			cases[i].Marker = p.Marker
		}
		b, _ := json.MarshalIndent(cases, "", " ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want []placeCase
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) < 20 {
		t.Fatalf("%d placement cases; want at least 20", len(want))
	}
	if len(want) != len(cases) {
		t.Fatalf("%d cases in the file, the code makes %d", len(want), len(cases))
	}
	for i, w := range want {
		p := conformancePlace(cases[i])
		if w.Name != cases[i].Name {
			t.Fatalf("case %d is %s, the file says %s", i, cases[i].Name, w.Name)
		}
		if w.Behind != (p.Depth <= 0) {
			t.Errorf("%s: behind = %v, the file says %v", w.Name, p.Depth <= 0, w.Behind)
		}
		if w.Marker != p.Marker {
			t.Errorf("%s: marker = %v, the file says %v", w.Name, p.Marker, w.Marker)
		}
		checkNum(t, w.Name, "x", p.X, w.X, placeTol)
		checkNum(t, w.Name, "y", p.Y, w.Y, placeTol)
		checkNum(t, w.Name, "px", p.Px, w.Px, placeTol)
	}
}

// checkNum compares a number to the file's: null means infinite or absent, and must match null.
func checkNum(t *testing.T, name, what string, got float64, want *float64, tol float64) {
	t.Helper()
	g := fp(got)
	switch {
	case g == nil && want == nil:
		return
	case g == nil || want == nil:
		t.Errorf("%s: %s = %v, the file says %v", name, what, got, want)
	case math.Abs(*g-*want) > tol*math.Max(1, math.Abs(*want)):
		t.Errorf("%s: %s = %v, the file says %v", name, what, *g, *want)
	}
}

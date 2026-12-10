// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
	"testing"
)

func placeOf(t *testing.T, s *Scene, key string) Placed {
	t.Helper()
	for _, p := range s.Place(800, 600) {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("no placement for %s", key)
	return Placed{}
}

func TestScenePlacesAheadInTheMiddle(t *testing.T) {
	s := NewScene("v", 90)
	s.View = SceneView{Bearing: 0, Mark: 0}
	s.Contacts["ahead"] = &SceneContact{Bearing: 0, Mark: 0, DistanceM: 1000, SizeM: 100}
	p := placeOf(t, s, "ahead")
	if math.Abs(p.X-400) > 1e-6 || math.Abs(p.Y-300) > 1e-6 || p.Depth <= 0 {
		t.Fatalf("ahead at %+v, want the middle", p)
	}
}

func TestScenePortIsOnTheLeft(t *testing.T) {
	s := NewScene("v", 90)
	s.View = SceneView{Bearing: 0}
	// bearing 90 is the port side of a ship facing 0: the picture's left
	s.Contacts["port"] = &SceneContact{Bearing: 90, DistanceM: 1000, SizeM: 100}
	if p := placeOf(t, s, "port"); !(p.X < 400) {
		t.Fatalf("port contact at x %v, want left of the middle", p.X)
	}
}

func TestScenePrecisionAtFarDistanceAndTopMagnification(t *testing.T) {
	s := NewScene("v", 90)
	s.View = SceneView{Bearing: 0, Mag: 1e6}
	// a body 1e7 m across at 1e11 m, a tiny angle off the view: float64 holds the offset
	angle := 1e-6 // radians, as degrees
	s.Contacts["far"] = &SceneContact{Bearing: angle * 180 / math.Pi, DistanceM: 1e11, SizeM: 1e7}
	p := placeOf(t, s, "far")
	if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.Px, 0) || p.Px <= 0 {
		t.Fatalf("far placement %+v", p)
	}
	// bearing 90 is port, the picture's left: the offset is the magnified half width times the angle over tan(fov/2)
	// (here that is the whole half width, so the contact sits at the left edge, x 0)
	fov := MagFov(90, 1e6)
	want := 400 - (400/math.Tan(rad(fov)/2))*math.Tan(angle)
	if math.Abs(p.X-want) > 1e-3*400 || p.X > 400 {
		t.Fatalf("x %v, want about %v", p.X, want)
	}
	if math.Abs(p.Px-ApparentPx(800, 1e7, 1e11, fov)) > 1e-9*p.Px {
		t.Fatalf("apparent px %v", p.Px)
	}
}

func TestSceneFacingOrientsATrackedContact(t *testing.T) {
	// a contact dead ahead (bearing 0) that shows us its nose (facing 0) points back at us: heading 180
	if got := headingFromFacing(0, 0); math.Abs(got-180) > 1e-9 {
		t.Fatalf("nose towards us: heading %v, want 180", got)
	}
	// showing us its port (facing 90) turns its heading a quarter round
	if got := headingFromFacing(0, 90); math.Abs(got-90) > 1e-9 {
		t.Fatalf("port towards us: heading %v, want 90", got)
	}
}

func TestSceneMarkersAndTarget(t *testing.T) {
	s := NewScene("v", 90)
	s.Markers["blip"] = &SceneMarker{Bearing: 0, DistanceM: 1e9, Glyph: "+"}
	s.Contacts["hidden"] = &SceneContact{Bearing: 0, DistanceM: 1e9, SizeM: 10}
	s.Target = "hidden"
	s.Labels["blip"] = "contact 4"
	pl := s.Place(800, 600)
	var blip, hidden Placed
	for _, p := range pl {
		if p.Key == "blip" {
			blip = p
		}
		if p.Key == "hidden" {
			hidden = p
		}
	}
	if !blip.Marker || blip.Label != "contact 4" {
		t.Fatalf("marker %+v", blip)
	}
	if !hidden.Marker || !hidden.Target {
		t.Fatalf("far contact %+v: want a marker and the target", hidden)
	}
}

func TestSceneApplyMergesAndRefusesWholePatch(t *testing.T) {
	s := NewScene("v", 90)
	if err := s.Apply(map[string]any{"contacts": map[string]any{"a": map[string]any{"bearing": 10.0, "distance_m": 500.0, "size_m": 40.0}}}); err != nil {
		t.Fatal(err)
	}
	// a partial update keeps the other keys
	if err := s.Apply(map[string]any{"contacts": map[string]any{"a": map[string]any{"distance_m": 450.0}}}); err != nil {
		t.Fatal(err)
	}
	if c := s.Contacts["a"]; c.Bearing != 10 || c.DistanceM != 450 || c.SizeM != 40 {
		t.Fatalf("merged contact %+v", c)
	}
	// a refused patch changes nothing, even its valid parts
	err := s.Apply(map[string]any{"target": "a", "view": map[string]any{"mark": 120.0}})
	if err == nil {
		t.Fatal("a mark of 120 was accepted")
	}
	if s.Target != "" {
		t.Fatal("the valid part of a refused patch was applied")
	}
	// false removes
	if err := s.Apply(map[string]any{"contacts": map[string]any{"a": false}}); err != nil || len(s.Contacts) != 0 {
		t.Fatalf("remove: %v, %d left", err, len(s.Contacts))
	}
}

func TestSceneLimits(t *testing.T) {
	s := NewScene("v", 90)
	for i := 0; i <= MaxContacts; i++ {
		s.Contacts[string(rune(0x100+i))] = &SceneContact{}
	}
	if err := s.Validate(); err == nil {
		t.Fatal("too many contacts accepted")
	}
}

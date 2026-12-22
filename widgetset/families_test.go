// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"slices"
	"strings"
	"testing"
)

// own are the widgets the test defined: the built-in ones (listed even when their package is not
// installed) are left out.
func own(l []Status) []Status {
	var out []Status
	for _, st := range l {
		if !st.BuiltIn {
			out = append(out, st)
		}
	}
	return out
}

func ownDefs(l []Def) []Def {
	var out []Def
	for _, d := range l {
		if !d.BuiltIn {
			out = append(out, d)
		}
	}
	return out
}

// famHost is a fakeHost that knows each world's game family.
type famHost struct {
	fakeHost
	fam   map[string]string
	known map[string]bool
}

func (h *famHost) GameFamily(w string) (string, bool) { return h.fam[w], h.known[w] }

func familySet(t *testing.T, families ...string) (*Set, *famHost) {
	t.Helper()
	s, base, _ := newSet(t)
	h := &famHost{fakeHost: *base, fam: map[string]string{}, known: map[string]bool{}}
	s.host = h
	d, _ := s.Get("hp")
	d.Families = families
	if err := s.Define(d, "hp"); err != nil {
		t.Fatal(err)
	}
	return s, h
}

func one(t *testing.T, s *Set, w string) Status {
	t.Helper()
	l, err := s.List(w)
	l = own(l)
	if err != nil || len(l) != 1 {
		t.Fatal(err, l)
	}
	return l[0]
}

// A MUSH-type game that sends Char.Vitals is not offered a widget made for room games; a room game is.
func TestFamilyHoldsSuggestionBack(t *testing.T) {
	s, h := familySet(t, "diku", "lp")
	h.fam["A"], h.known["A"] = "mush", true
	h.fam["B"], h.known["B"] = "diku", true
	s.Saw("A", "Char.Vitals")
	s.Saw("B", "Char.Vitals")
	if st := one(t, s, "A"); st.Suggested || !strings.Contains(st.Held, "MUSH-type") {
		t.Fatalf("mush: %+v", st)
	}
	if st := one(t, s, "B"); !st.Suggested || st.Held != "" {
		t.Fatalf("diku: %+v", st)
	}
	// holding back a suggestion never stops the player switching it on
	if _, err := s.On("A", "hp", false); err != nil {
		t.Fatal(err)
	}
}

// Until the game type is settled nothing limited by family is offered; it appears when it settles,
// and "other" (settled, no family) is not held back.
func TestFamilyWaitsForTheGameType(t *testing.T) {
	s, h := familySet(t, "diku")
	s.Saw("A", "Char.Vitals")
	if st := one(t, s, "A"); st.Suggested || st.Held == "" {
		t.Fatalf("unsettled: %+v", st)
	}
	h.fam["A"], h.known["A"] = "diku", true
	if st := one(t, s, "A"); !st.Suggested {
		t.Fatalf("settled to diku: %+v", st)
	}
	h.fam["A"] = ""
	if st := one(t, s, "A"); !st.Suggested {
		t.Fatalf("other: %+v", st)
	}
	h.fam["A"] = "mush"
	if st := one(t, s, "A"); st.Suggested {
		t.Fatalf("changed to mush: %+v", st)
	}
}

// No Families: no restriction, with or without a host that knows families.
func TestNoFamiliesNoRestriction(t *testing.T) {
	s, h := familySet(t)
	h.fam["A"], h.known["A"] = "mush", true
	s.Saw("A", "Char.Vitals")
	if st := one(t, s, "A"); !st.Suggested {
		t.Fatalf("%+v", st)
	}
}

// The first-party widgets name packages that exist, and the old ids still reach them.
func TestKnownPackageIDs(t *testing.T) {
	want := map[string]string{"map": "waypointmu/waypoint-mapper", "vitals": "waypointmu/waypoint-vitals", "chat": "waypointmu/waypoint-chat", "room": "waypointmu/waypoint-room"}
	for _, d := range Known {
		if w, ok := want[d.ID]; ok && d.Package != w {
			t.Errorf("%s loads %s, not %s", d.ID, d.Package, w)
		}
		if _, old := oldPackages[strings.ToLower(d.Package)]; old {
			t.Errorf("%s still names an old package id", d.ID)
		}
	}
	for _, id := range []string{"map", "vitals"} {
		for _, d := range Known {
			if d.ID == id && (d.Never == nil || !slices.Contains(d.Never.Values, "mush")) {
				t.Errorf("%s would be offered to MUSH games", id)
			}
		}
	}
	for _, d := range Known {
		if d.ID == "objects" {
			t.Error("the Object Editor is no widget")
		}
	}
	for _, d := range Known {
		if d.ID == "chat" && d.Never != nil {
			t.Error("chat suits every game")
		}
	}
}

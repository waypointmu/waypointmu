// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// lookSpecs are a world package and the look "red" that is linked to it (the look names the world it styles).
func lookSpecs(t *testing.T) (world, look PackageSpec) {
	t.Helper()
	world = PackageSpec{ID: "dev/a/world", Dir: write(t, lookFiles("", `<label id="t" text="world"/>`))}
	look = PackageSpec{ID: "dev/a/look", Dir: write(t, lookFiles("red", `<label id="t" text="red"/>`))}
	return world, look
}

// missingThemes lists the look names reported as missing_theme on the host.
func missingThemes(h *fakeHost) []string {
	var out []string
	for _, r := range h.reports {
		if strings.Contains(r, "missing_theme") {
			out = append(out, r)
		}
	}
	return out
}

// The world package comes first and its look second, with the place already naming the look: the look is found once
// both are in, so nothing is reported missing.
func TestAddPackagesFindsALookListedAfterItsWorld(t *testing.T) {
	h := &linkHost{fakeHost: fakeHost{subs: map[string]bool{}}, links: map[string][]string{"dev/a/look": {"dev/a/world"}}}
	e := New(Options{Caps: guiCaps, Host: h})
	w := e.Open("s1", "w", "mud.example.org:4000")
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "1", Theme: "red"}})
	world, look := lookSpecs(t)
	for i, err := range w.AddPackages([]PackageSpec{world, look}) {
		if err != nil {
			t.Fatalf("spec %d: %v", i, err)
		}
	}
	w.flush()
	if got := missingThemes(&h.fakeHost); len(got) != 0 {
		t.Fatalf("a look that is installed is reported missing: %v", got)
	}
}

// A look that is not installed at all is still reported.
func TestAddPackagesReportsAnAbsentLook(t *testing.T) {
	h := &linkHost{fakeHost: fakeHost{subs: map[string]bool{}}, links: map[string][]string{"dev/a/world": {"dev/a/look"}}}
	e := New(Options{Caps: guiCaps, Host: h})
	w := e.Open("s1", "w", "mud.example.org:4000")
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "1", Theme: "red"}})
	world, _ := lookSpecs(t)
	if errs := w.AddPackages([]PackageSpec{world}); errs[0] != nil {
		t.Fatal(errs[0])
	}
	w.flush()
	if got := missingThemes(&h.fakeHost); len(got) == 0 {
		t.Fatal("a look that is not installed is not reported")
	}
}

// Errors come back index-aligned, and a bad spec does not stop the good ones.
func TestAddPackagesErrorsAreIndexAligned(t *testing.T) {
	h := &linkHost{fakeHost: fakeHost{subs: map[string]bool{}}, links: map[string][]string{}}
	e := New(Options{Caps: guiCaps, Host: h})
	w := e.Open("s1", "w", "mud.example.org:4000")
	world, _ := lookSpecs(t)
	bad := PackageSpec{ID: "dev/a/broken", Dir: t.TempDir()}
	errs := w.AddPackages([]PackageSpec{bad, world})
	if len(errs) != 2 || errs[0] == nil || errs[1] != nil {
		t.Fatalf("errors %v, want the first refused and the second added", errs)
	}
	if !slices.Contains(w.Packages(), "dev/a/world") {
		t.Fatal("the good package was not added after the bad one")
	}
}

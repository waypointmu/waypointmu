// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"slices"
	"strings"
	"testing"
)

const allWorldsAttrs = `,"attributes":{"waypointmu-client":{"defaults":{"activeByDefault":true,"scope":"all","reason":"One click away in every world."}}}`

func TestRegistryDefaultsOf(t *testing.T) {
	attrs := map[string]any{"waypointmu-client": map[string]any{"defaults": map[string]any{"activeByDefault": true, "scope": "all", "reason": "why"}}}
	d := RegistryDefaultsOf("waypointmu/x", attrs, true)
	if d == nil || d.Scope != "all" || d.Reason != "why" || !d.Heard {
		t.Fatalf("all: %+v", d)
	}
	attrs = map[string]any{"waypointmu-client": map[string]any{"defaults": map[string]any{"activeByDefault": true, "scope": map[string]any{"gameTypes": []any{"CobraMUSH"}}}}}
	d = RegistryDefaultsOf("waypointmu/x", attrs, false)
	if d == nil || d.Scope != "gameTypes" || !slices.Equal(d.GameTypes, []string{"cobramush"}) || d.Heard {
		t.Fatalf("types: %+v", d)
	}
	if RegistryDefaultsOf("a/b", map[string]any{"waypointmu-client": map[string]any{"categories": 1}}, true) != nil || RegistryDefaultsOf("a/b", nil, true) != nil {
		t.Fatal("no defaults declared: nil")
	}
}

// A world package that asks to be on in every world installs with no world at all, is on in every world that
// made no choice, and "only certain worlds" is a switch-off in the others. The steps come in order.
func TestInstallAllWorldsDefaultNeedsNoWorld(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "waypointmu/quickbar"
	m.o.Std.Shipped = []string{id}
	repo.Add(worldPkg(id, "1.0.0", allWorldsAttrs))
	var steps []StepEvent
	m.o.Steps = func(e StepEvent) { steps = append(steps, e) }
	done, _ := ok(t)
	m.Install(Request{World: "", Arg: id, LibraryOnly: true}, done)
	for _, w := range []string{"W1", "W2"} {
		if a := m.PackageActivation(w, id); !a.Known || !a.Active || !a.ByDefault {
			t.Fatalf("%s: %+v", w, a)
		}
	}
	if _, err := m.Disable("W2", id); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("W2", id); a.Active {
		t.Fatalf("W2 should be off: %+v", a)
	}
	if a := m.PackageActivation("W1", id); !a.Active {
		t.Fatalf("W1 should stay on: %+v", a)
	}
	var names []string
	for _, s := range steps {
		names = append(names, s.Step)
	}
	if got := strings.Join(names, ","); got != "resolving,downloaded,asking,installing,done" {
		t.Fatalf("steps %s", got)
	}
	if steps[1].ID != id || steps[1].Version != "1.0.0" {
		t.Fatalf("downloaded: %+v", steps[1])
	}
}

// A declined install, and an unknown package, each end in a failed step that carries the error text.
func TestInstallStepsFailedCarriesError(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	const id = "waypointmu/vitals"
	repo.Add(worldPkg(id, "1.0.0", ""))
	a.yes = false
	var steps []StepEvent
	m.o.Steps = func(e StepEvent) { steps = append(steps, e) }
	var err error
	m.Install(Request{World: "", Arg: id, LibraryOnly: true}, func(_ string, e error) { err = e })
	if err == nil || len(steps) == 0 {
		t.Fatalf("%v %v", err, steps)
	}
	if last := steps[len(steps)-1]; last.Step != StepFailed || !strings.Contains(last.Error, "declined") {
		t.Fatalf("last %+v", last)
	}
	steps = nil
	m.Install(Request{World: "", Arg: "waypointmu/nope", LibraryOnly: true}, func(_ string, e error) { err = e })
	if err == nil || len(steps) == 0 || steps[len(steps)-1].Step != StepFailed || steps[len(steps)-1].Error == "" {
		t.Fatalf("unknown: %v %+v", err, steps)
	}
}

// The browser runs the app's own copy of a library from the page and has no record of it: a package that needs
// it must still install (the plan lists the library as a new dependency), and the app's copy stays the one used.
func TestInstallNeedingAManagedLibraryWithNoRecord(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "waypointmu/needs-core"
	repo.Add(libManifest("0.1.3"), map[string]string{"layout.js": "export const v='0.1.3'"})
	m.o.Managed = ManagedSet(map[string]string{"waypointmu/layout-core": "0.1.5"})
	repo.Add(worldPkg(id, "1.0.0", `,"requires":[{"id":"waypointmu/layout-core","version":"^0.1.0"}]`))
	done, msg := ok(t)
	m.Install(Request{World: "", Arg: id, LibraryOnly: true}, done)
	if !strings.Contains(*msg, "Installed "+id) {
		t.Fatalf("said %q", *msg)
	}
	for _, r := range m.stdRecords() {
		if r.ID == "waypointmu/layout-core" {
			t.Fatalf("the app's library was given a record of another version: %+v", r)
		}
	}
	// but asking for the managed package itself is still refused
	var err error
	m.Install(Request{World: "", Arg: "waypointmu/layout-core", LibraryOnly: true}, func(_ string, e error) { err = e })
	if err == nil || !strings.Contains(err.Error(), "managed by the app") {
		t.Fatalf("direct install: %v", err)
	}
}

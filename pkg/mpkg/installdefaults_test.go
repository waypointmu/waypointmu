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
	d := RegistryDefaultsOf("c/waypointmu/x", attrs, true)
	if d == nil || d.Scope != "all" || d.Reason != "why" || !d.Heard {
		t.Fatalf("all: %+v", d)
	}
	attrs = map[string]any{"waypointmu-client": map[string]any{"defaults": map[string]any{"activeByDefault": true, "scope": map[string]any{"gameTypes": []any{"CobraMUSH"}}}}}
	d = RegistryDefaultsOf("c/waypointmu/x", attrs, false)
	if d == nil || d.Scope != "gameTypes" || !slices.Equal(d.GameTypes, []string{"cobramush"}) || d.Heard {
		t.Fatalf("types: %+v", d)
	}
	if RegistryDefaultsOf("dev/a/b", map[string]any{"waypointmu-client": map[string]any{"categories": 1}}, true) != nil || RegistryDefaultsOf("dev/a/b", nil, true) != nil {
		t.Fatal("no defaults declared: nil")
	}
}

// A world package that asks to be on in every world installs with no world at all, is on in every world that
// made no choice, and "only certain worlds" is a switch-off in the others. The steps come in order.
func TestInstallAllWorldsDefaultNeedsNoWorld(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/quickbar"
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
	const id = "c/waypointmu/vitals"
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
	m.Install(Request{World: "", Arg: "c/waypointmu/nope", LibraryOnly: true}, func(_ string, e error) { err = e })
	if err == nil || len(steps) == 0 || steps[len(steps)-1].Step != StepFailed || steps[len(steps)-1].Error == "" {
		t.Fatalf("unknown: %v %+v", err, steps)
	}
}

// A package on by default, installed with no world while worlds are open, starts in each open world at once (and
// not in a world that chose off); a world opened later gets it from its own connect.
func TestInstallDefaultOnStartsInOpenWorlds(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/quickbar"
	m.o.Std.Shipped = []string{id}
	m.o.Worlds = func() []string { return []string{"W1", "W2"} }
	repo.Add(worldPkg(id, "1.0.0", allWorldsAttrs))
	var msg string
	m.Install(Request{World: "", Arg: id}, func(s string, err error) {
		if err != nil {
			t.Fatal(err)
		}
		msg = s
	})
	for _, w := range []string{"W1", "W2"} {
		if !m.PackageRunning(w, id) {
			t.Fatalf("not running in %s (%s)", w, msg)
		}
	}
	if !strings.Contains(msg, "active in W1, W2") {
		t.Fatalf("message %q", msg)
	}
}

// With no world open, the install says it is in the library and starts nothing.
func TestInstallDefaultOnNoOpenWorld(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/quickbar"
	m.o.Std.Shipped = []string{id}
	m.o.Worlds = func() []string { return nil }
	repo.Add(worldPkg(id, "1.0.0", allWorldsAttrs))
	var msg string
	m.Install(Request{World: "", Arg: id}, func(s string, err error) {
		if err != nil {
			t.Fatal(err)
		}
		msg = s
	})
	if m.PackageRunning("W1", id) || !strings.Contains(msg, "in your library") {
		t.Fatalf("message %q", msg)
	}
	if a := m.PackageActivation("W1", id); !a.Active {
		t.Fatalf("W1 should follow the default: %+v", a)
	}
}

// "Only certain worlds": after the install started it in every open world, switching it off in a world stops it
// there and the manager reports it off.
func TestInstallDefaultOnThenSwitchedOffStops(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/quickbar"
	m.o.Std.Shipped = []string{id}
	m.o.Worlds = func() []string { return []string{"W1", "W2"} }
	repo.Add(worldPkg(id, "1.0.0", allWorldsAttrs))
	m.Install(Request{World: "", Arg: id}, func(string, error) {})
	if _, err := m.Disable("W2", id); err != nil {
		t.Fatal(err)
	}
	if m.PackageRunning("W2", id) || m.PackageActivation("W2", id).Active {
		t.Fatalf("W2 still on: running %v %+v", m.PackageRunning("W2", id), m.PackageActivation("W2", id))
	}
	if !m.PackageRunning("W1", id) || !m.PackageActivation("W1", id).Active {
		t.Fatal("W1 should stay on")
	}
}

// A package on by default, installed while no world was open, starts in a world opened later (its attach).
func TestInstallDefaultOnStartsInWorldOpenedLater(t *testing.T) {
	m, ft, _, repo := stdSetup(t)
	const id = "c/waypointmu/quickbar"
	m.o.Std.Shipped = []string{id}
	m.o.Worlds = func() []string { return nil }
	repo.Add(worldPkg(id, "1.0.0", allWorldsAttrs))
	m.Install(Request{World: "", Arg: id}, func(string, error) {})
	m.Attach("W1", ft)
	if !m.PackageRunning("W1", id) {
		t.Fatal("not started in the world opened later")
	}
	if _, err := m.Disable("W2", id); err != nil {
		t.Fatal(err)
	}
	m.Attach("W2", ft)
	if m.PackageRunning("W2", id) {
		t.Fatal("started in a world that chose off")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import "testing"

// A shipped package the player removed stays removed at every start, but Restore puts it back from the
// client's own copy: installed, listed with its widget descriptor, available and off in every world,
// and it runs in a world once the player switches it on.
func TestRestoreShippedPutsARemovedPackageBack(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "waypointmu/waypoint-room"
	m.o.Std.Shipped = []string{id}
	done, _ := ok(t)
	man, files := worldPkg(id, "1.0.0", `,"attributes":{"waypointmu-client":{"widget":{"id":"room","name":"Room"}}}`)
	archive := repoArchive(t, repo, man, files)

	m.InstallShipped(archive, done)
	if !m.DeclaresWidget(id) {
		t.Fatal("the shipped package is not a widget package")
	}
	m.UninstallEverywhere(id, false, done)
	if _, found := m.stdGet("", id); found || m.DeclaresWidget(id) {
		t.Fatal("not removed")
	}
	m.InstallShipped(archive, done) // the next start
	if _, found := m.stdGet("", id); found {
		t.Fatal("a removed shipped package came back by itself")
	}
	m.RestoreShipped(archive, done)
	r, found := m.stdGet("", id)
	if !found || r.Default {
		t.Fatalf("restored: found=%v %+v", found, r)
	}
	if !m.DeclaresWidget(id) {
		t.Fatal("the restored package is not in the widget list")
	}
	if a := m.PackageActivation("W", id); !a.Known || a.Active {
		t.Fatalf("available, not on: %+v", a)
	}
	m.Activate("W", id, ActivateOptions{}, done)
	if !m.PackageRunning("W", id) {
		t.Fatal("it does not run once switched on")
	}
	// restoring what is installed changes nothing
	m.RestoreShipped(archive, done)
	if a := m.PackageActivation("W", id); !a.Active {
		t.Fatalf("a second restore switched it off: %+v", a)
	}
}

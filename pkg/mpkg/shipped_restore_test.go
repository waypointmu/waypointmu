// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/gmcpkg"
)

const roomWidget = `,"attributes":{"waypointmu-client":{"widget":{"id":"room","name":"Room"}}}`

// A package that comes with the client is never removed: Remove (in a world) and Uninstall (everywhere)
// disable it, keeping the record, its widget descriptor and its data; Enable is the way back.
func TestShippedPackageIsDisabledNotRemoved(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/waypoint-room"
	m.o.Std.Shipped = []string{id}
	done, msg := ok(t)
	man, files := worldPkg(id, "1.0.0", roomWidget)
	archive := repoArchive(t, repo, man, files)
	m.InstallShipped(archive, done)
	m.Activate("W", id, ActivateOptions{}, done)
	if !m.PackageRunning("W", id) {
		t.Fatal("not running")
	}
	m.Uninstall("W", id, done) // Remove, from a world
	if _, found := m.stdGet("", id); !found || !m.DeclaresWidget(id) {
		t.Fatal("a shipped package was removed")
	}
	a := m.PackageActivation("W", id)
	if a.Active || a.Choice != "off" || a.Removed || m.PackageRunning("W", id) {
		t.Fatalf("disabled in the world: %+v", a)
	}
	if m.stdRecordsReason("W", id) != reasonDisabled {
		t.Fatalf("reason %q", m.stdRecordsReason("W", id))
	}
	m.UninstallEverywhere(id, false, done)
	if r, found := m.stdGet("", id); !found || !r.Disabled || !m.DeclaresWidget(id) {
		t.Fatalf("uninstall everywhere removed it: %+v %v (%s)", r, found, *msg)
	}
	// Enable is the single way back
	if _, err := m.stdResume(id); err != nil {
		t.Fatal(err)
	}
	m.Activate("W", id, ActivateOptions{}, done)
	if !m.PackageRunning("W", id) {
		t.Fatal("does not run again after Enable")
	}
}

// A shipped package that is missing (never installed, or taken out under the earlier rule) is installed
// again at start, off in every world; the "removed" marks the earlier rule left are migrated to
// "disabled" once, and stay the player's explicit off.
func TestShippedMissingIsInstalledAgainAndRemovedMarksMigrate(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/waypoint-room"
	m.o.Std.Shipped = []string{id}
	done, _ := ok(t)
	man, files := worldPkg(id, "1.0.0", roomWidget)
	archive := repoArchive(t, repo, man, files)
	m.InstallShipped(archive, done)
	// the earlier rule: removed from W, leaving a "removed" mark
	if err := m.stdChoose(id, "W", no(), reasonRemoved); err != nil {
		t.Fatal(err)
	}
	m.InstallShipped(archive, done) // a start
	if got := m.stdRecordsReason("W", id); got != reasonDisabled {
		t.Fatalf("mark %q", got)
	}
	if a := m.PackageActivation("W", id); a.Active || a.Choice != "off" || a.Removed {
		t.Fatalf("still the player's off: %+v", a)
	}
	// gone altogether (an earlier uninstall, with the seen-version record left behind)
	g, _ := m.Std()
	if _, err := g.Uninstall("", id, gmcpkg.RemoveOptions{}); err != nil {
		t.Fatal(err)
	}
	m.stdChanged()
	if _, found := m.stdGet("", id); found {
		t.Fatal("not gone")
	}
	m.InstallShipped(archive, done) // a start
	r, found := m.stdGet("", id)
	if !found || r.Default || !m.DeclaresWidget(id) {
		t.Fatalf("installed again: found=%v %+v", found, r)
	}
	if a := m.PackageActivation("W", id); a.Active {
		t.Fatalf("on without anyone's say: %+v", a)
	}
	m.Activate("W", id, ActivateOptions{}, done)
	if !m.PackageRunning("W", id) {
		t.Fatal("does not run once enabled")
	}
	m.RestoreShipped(archive, done) // the button: changes nothing that is there
	if a := m.PackageActivation("W", id); !a.Active {
		t.Fatalf("restore switched it off: %+v", a)
	}
}

func (m *Manager) stdRecordsReason(world, id string) string {
	r, ok := m.stdGet("", id)
	if !ok {
		return ""
	}
	return r.Worlds[m.canon(world)].Reason
}

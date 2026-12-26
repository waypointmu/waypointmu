// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strings"
	"testing"
)

// What "uninstall" does to a shipped client-level extension (the object editor), from the package page
// (everywhere) and from /package uninstall in a world (here), and what a restart does afterwards.
func TestShippedClientExtensionUninstall(t *testing.T) {
	m, ft, _, repo := stdSetup(t)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	man, files := clientExt(id, "1.0.0", "send", "waypointmu-engine/ui:screen")
	archive := repoArchive(t, repo, man, files)
	done, last := ok(t)

	m.InstallShipped(archive, done)
	if r, found := m.stdGet("", id); !found || !r.ClientWide {
		t.Fatalf("not installed client-wide: %+v %v", r, found)
	}

	// from a world: a client-wide package is not taken out of the library
	var herr error
	var hmsg string
	m.Uninstall("W", id, func(msg string, err error) { hmsg, herr = msg, err })
	r, found := m.stdGet("", id)
	t.Logf("after Uninstall(W): installed=%v clientWide=%v message=%q err=%v", found, found && r.ClientWide, hmsg, herr)
	if !found || !r.ClientWide {
		t.Fatalf("a world uninstall removed a client-wide package: %+v %v", r, found)
	}
	if herr == nil || !strings.Contains(herr.Error(), "Uninstall everywhere") {
		t.Fatalf("a world uninstall of a client-wide package does not say what to do: %v", herr)
	}

	// everywhere: gone, grants gone, nothing running
	m.UninstallEverywhere(id, false, done)
	if _, found := m.stdGet("", id); found {
		t.Fatalf("still installed after Uninstall everywhere: %s", *last)
	}
	if ok, _ := m.mustStd(t).Allowed("", id, "send"); ok {
		t.Error("grant survived the uninstall")
	}
	if ft.loaded[id] != 0 || len(m.stdRunningIn(id)) != 0 {
		t.Errorf("still running: loaded %v in %v", ft.loaded, m.stdRunningIn(id))
	}

	// a restart with the same shipped version does not bring it back, however often it starts
	for i := 0; i < 3; i++ {
		m.InstallShipped(archive, done)
		if _, found := m.stdGet("", id); found {
			t.Fatalf("came back at start %d", i+1)
		}
	}
}

// A world package that comes with the client is available but not active by default in any world;
// the one the account already had keeps what it had; a newer shipped version does not flip it.
func TestShippedWorldPackageInstallsOff(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/waypoint-chat"
	m.o.Std.Shipped = []string{id}
	done, _ := ok(t)
	man, files := worldPkg(id, "1.0.0", "")
	m.InstallShipped(repoArchive(t, repo, man, files), done)
	r, found := m.stdGet("", id)
	if !found || r.Default {
		t.Fatalf("shipped world package: found=%v default=%v", found, r.Default)
	}
	if a := m.PackageActivation("AnyWorld", id); !a.Known || a.Active || a.ByDefault {
		t.Fatalf("active in a world that chose nothing: %+v", a)
	}
	// the player switches it on for the world, and then a newer shipped version arrives
	m.Activate("W", id, ActivateOptions{}, done)
	man2, files2 := worldPkg(id, "1.1.0", "")
	m.InstallShipped(repoArchive(t, repo, man2, files2), done)
	if a := m.PackageActivation("W", id); !a.Active || a.Choice != "on" {
		t.Fatalf("update changed the world's choice: %+v", a)
	}
}

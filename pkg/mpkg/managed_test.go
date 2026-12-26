// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
)

func failing(t *testing.T) (Done, *error) {
	t.Helper()
	got := new(error)
	return func(_ string, err error) { *got = err }, got
}

func wantManaged(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, ErrManaged) {
		t.Fatalf("%s: %v, want a refusal because the package is managed", what, err)
	}
	var me *ManagedError
	if !errors.As(err, &me) || !strings.Contains(err.Error(), "managed by the app") {
		t.Fatalf("%s: the refusal is not the typed one: %v", what, err)
	}
}

func managedSetup(t *testing.T, version string) (*Manager, string, []byte, func(v string) []byte) {
	t.Helper()
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	arch := func(v string) []byte { man, files := worldPkg(id, v, ""); return repo.Archive(man, files) }
	return m, id, arch(version), arch
}

// The build's copy replaces an installed one, older or newer, and the player's choices stay.
func TestManagedSwapReplacesOlderAndNewer(t *testing.T) {
	for _, installed := range []string{"1.0.0", "1.9.0"} {
		m, id, baked, arch := managedSetup(t, "1.2.0")
		done, _ := ok(t)
		// an earlier copy (before the package was declared managed), switched off in W by the player
		m.InstallShipped(arch(installed), done)
		if r, _ := m.stdGet("", id); r.Version != installed {
			t.Fatalf("setup: %s", r.Version)
		}
		off := false
		if err := m.mustStd(t).Activate("", id, "W", gmcpkg.Activation{Active: &off}); err != nil {
			t.Fatal(err)
		}
		m.o.Managed = ManagedSet(map[string]string{"c/waypointmu/editor": "1.2.0"})

		var failed []string
		m.ReconcileManaged([][]byte{baked}, func(_, _ string, err error) {
			if err != nil {
				t.Errorf("%v", err)
			}
		}, func(f []string) { failed = f })
		if len(failed) != 0 {
			t.Fatalf("failed: %v", failed)
		}
		r, found := m.stdGet("", id)
		if !found || r.Version != "1.2.0" {
			t.Fatalf("installed %s: now %s (%v), want the build's 1.2.0", installed, r.Version, found)
		}
		if a, had := r.Worlds["W"]; installed == "1.9.0" && (!had || a.Active == nil || *a.Active) {
			t.Errorf("the player's switch in W was lost in the swap: %+v", r.Worlds)
		}
		// a second start has nothing to do
		m.ReconcileManaged([][]byte{baked}, nil, nil)
		if r, _ := m.stdGet("", id); r.Version != "1.2.0" {
			t.Fatalf("second pass: %s", r.Version)
		}
	}
}

// A managed package the host carries no archive of (the web client's page copy) has a stale record removed.
func TestManagedSwapRemovesStaleRecordWithoutArchive(t *testing.T) {
	m, id, _, arch := managedSetup(t, "1.0.0")
	done, _ := ok(t)
	m.InstallShipped(arch("1.0.0"), done)
	m.o.Managed = ManagedSet(map[string]string{id: "1.3.0"})
	var failed []string
	m.ReconcileManaged(nil, func(_, _ string, err error) { t.Error(err) }, func(f []string) { failed = f })
	if _, found := m.stdGet("", id); found || len(failed) != 0 {
		t.Fatalf("the stale record is still there (found %v, failed %v)", found, failed)
	}
}

func TestManagedRefusedOnEveryPath(t *testing.T) {
	m, id, baked, _ := managedSetup(t, "1.2.0")
	done, _ := ok(t)
	m.InstallShipped(baked, done)
	m.o.Managed = ManagedSet(map[string]string{"editor": "1.2.0"})
	// the name by which anything asks does not matter
	for _, name := range []string{id, "editor", "C/WAYPOINTMU/Editor"} {
		d, got := failing(t)
		m.Install(Request{World: "W", Arg: name}, d)
		wantManaged(t, "install "+name, *got)
	}
	// a file that carries it
	file := filepath.Join(t.TempDir(), "editor-1.2.0.mudcpk")
	if err := os.WriteFile(file, baked, 0o600); err != nil {
		t.Fatal(err)
	}
	d, got := failing(t)
	m.Install(Request{World: "W", Arg: file}, d)
	wantManaged(t, "install from a file", *got)

	d, got = failing(t)
	m.Update("W", id, d)
	wantManaged(t, "update", *got)
	d, got = failing(t)
	m.UninstallEverywhere(id, false, d)
	wantManaged(t, "uninstall everywhere", *got)
	if _, err := m.Pin(id, "1.2.0"); !errors.Is(err, ErrManaged) {
		t.Errorf("pin: %v", err)
	}
	if _, err := m.Rollback("W", id); !errors.Is(err, ErrManaged) {
		t.Errorf("rollback: %v", err)
	}
	if _, err := m.UseVersion("W", id, "1.0.0"); !errors.Is(err, ErrManaged) {
		t.Errorf("switch version: %v", err)
	}
	d, got = failing(t)
	m.Activate("W", id, ActivateOptions{Version: "1.0.0"}, d)
	wantManaged(t, "activate at a version", *got)

	// a game's offer
	var res []OfferResult
	m.InstallOffers("W", "game", false, []gmcpkg.Offer{{ID: id, Version: "9.9.9"}}, perm.PushAutomatic, nil, func(r []OfferResult) { res = r })
	if len(res) != 1 || res[0].State != OfferRefused || !strings.Contains(res[0].Detail, "managed") {
		t.Errorf("offer: %+v", res)
	}
	// still there, unchanged
	if r, found := m.stdGet("", id); !found || r.Version != "1.2.0" {
		t.Fatalf("changed by a refused call: %+v %v", r, found)
	}
	// an update of everything leaves it alone and says nothing about it
	d2, _ := ok(t)
	m.Update("W", "", d2)
	if r, _ := m.stdGet("", id); r.Version != "1.2.0" {
		t.Fatalf("update all changed it: %s", r.Version)
	}
	// what stays the player's: switching it on and off in a world
	if _, err := m.Enable("W", id); err != nil {
		t.Errorf("enable: %v", err)
	}
	// a managed library cannot be switched off, from any caller
	if _, err := m.Disable("W", id); !errors.Is(err, ErrManaged) {
		t.Errorf("disable: %v, want a managed refusal", err)
	}
	if _, err := m.Deactivate("W", id); !errors.Is(err, ErrManaged) {
		t.Errorf("deactivate: %v, want a managed refusal", err)
	}
	if err := m.DeactivateGlobal(id); !errors.Is(err, ErrManaged) {
		t.Errorf("deactivate global: %v, want a managed refusal", err)
	}
	if err := m.SetGlobalExcluded(id, "W", true); !errors.Is(err, ErrManaged) {
		t.Errorf("exclude: %v, want a managed refusal", err)
	}
	// Remove here would be a disable: refused; nothing is uninstalled
	d3, e3 := failing(t)
	m.Uninstall("W", id, d3)
	wantManaged(t, "uninstall", *e3)
	if _, found := m.stdGet("", id); !found {
		t.Fatal("a managed package was uninstalled")
	}
}

func TestManagedListingFlag(t *testing.T) {
	m, id, baked, _ := managedSetup(t, "1.2.0")
	done, _ := ok(t)
	m.InstallShipped(baked, done)
	flag := func() (bool, string) {
		for _, it := range m.LibraryItems() {
			if strings.EqualFold(it.ID, id) {
				return it.Managed, it.ManagedVersion
			}
		}
		t.Fatal("not listed")
		return false, ""
	}
	if on, _ := flag(); on {
		t.Fatal("managed with no hook")
	}
	m.o.Managed = ManagedSet(map[string]string{id: "1.2.0"})
	if on, v := flag(); !on || v != "1.2.0" {
		t.Fatalf("managed %v %q", on, v)
	}
	if m.IsManaged("c/waypointmu/other") {
		t.Fatal("another package is managed")
	}
}

// With no hook (the desktop) nothing is managed: a newer installed copy is not swapped for an older shipped one, and
// update, pin, uninstall and install behave as they always did.
func TestNoHookChangesNothing(t *testing.T) {
	m, id, _, arch := managedSetup(t, "1.0.0")
	done, _ := ok(t)
	m.InstallShipped(arch("1.9.0"), done)
	m.ReconcileManaged([][]byte{arch("1.2.0")}, func(_, _ string, err error) { t.Error(err) }, nil)
	if r, _ := m.stdGet("", id); r.Version != "1.9.0" {
		t.Fatalf("a newer installed copy was swapped for the shipped one: %s", r.Version)
	}
	for _, it := range m.LibraryItems() {
		if it.Managed || it.ManagedVersion != "" {
			t.Fatalf("%s flagged managed with no hook", it.ID)
		}
	}
	if m.IsManaged(id) || m.IsManaged("cairn-js") {
		t.Fatal("managed with no hook")
	}
	if _, err := m.Pin(id, "1.9.0"); err != nil {
		t.Errorf("pin: %v", err)
	}
	if _, err := m.Pin(id, ""); err != nil {
		t.Errorf("unpin: %v", err)
	}
	d, got := failing(t)
	m.Update("W", id, d)
	if errors.Is(*got, ErrManaged) {
		t.Errorf("update refused as managed: %v", *got)
	}
	d, got = failing(t)
	m.Install(Request{World: "W", Arg: "c/waypointmu/other"}, d)
	if errors.Is(*got, ErrManaged) {
		t.Errorf("install refused as managed: %v", *got)
	}
}

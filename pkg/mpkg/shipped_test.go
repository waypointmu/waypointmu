// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

func (m *Manager) mustStd(t *testing.T) *gmcpkg.Manager {
	t.Helper()
	g, err := m.Std()
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestInstallShipped(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	v1 := func() []byte { man, files := worldPkg(id, "1.0.0", ""); return repo.Archive(man, files) }()
	v2 := func() []byte { man, files := worldPkg(id, "1.1.0", ""); return repo.Archive(man, files) }()
	done, _ := ok(t)

	m.InstallShipped(v1, done)
	r, found := m.stdGet("", id)
	if !found || r.Version != "1.0.0" {
		t.Fatalf("not installed: %+v %v", r, found)
	}
	if len(a.list) != 0 {
		t.Fatal("the user was asked about a package that came with the program")
	}
	// it is part of the client: what it declares is allowed, with no question
	for _, name := range []string{"lines", "notify"} {
		if ok, err := m.mustStd(t).Allowed("W", id, name); err != nil || !ok {
			t.Fatalf("%s not granted to a shipped package: %v %v", name, ok, err)
		}
	}

	// it updates from the repository like any other package
	man, files := worldPkg(id, "1.0.5", "")
	repo.Add(man, files)
	g, err := m.Std()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.connectRepository(context.Background()); err != nil {
		t.Fatal(err)
	}
	ups, _, err := g.Updates(context.Background())
	if err != nil || len(ups) != 1 || ups[0].To != "1.0.5" {
		t.Fatalf("updates %+v %v", ups, err)
	}

	// the player "uninstalls" it: a package that comes with the client is only disabled, never removed
	m.UninstallEverywhere(id, false, done)
	if r, found := m.stdGet("", id); !found || !r.Disabled {
		t.Fatalf("a shipped package was removed, not disabled: %+v %v", r, found)
	}
	m.InstallShipped(v1, done)
	if r, found := m.stdGet("", id); !found || !r.Disabled {
		t.Fatalf("a start changed what the player disabled: %+v %v", r, found)
	}

	// a newer shipped version is installed again
	m.InstallShipped(v2, done)
	if r, found := m.stdGet("", id); !found || r.Version != "1.1.0" {
		t.Fatalf("the newer shipped version: %+v %v", r, found)
	}
	// and an older one never replaces it
	m.InstallShipped(v1, done)
	if r, _ := m.stdGet("", id); r.Version != "1.1.0" {
		t.Fatalf("downgraded to %s", r.Version)
	}
}

// An older copy a user installed from the repository (asked, trusted, no permissions yet) is brought up to the
// shipped version, and the permissions the package declares are allowed.
func TestInstallShippedUpgradesAnEarlierInstall(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	man, files := worldPkg(id, "1.0.0", "")
	repo.Add(man, files)
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: id}, done)
	if r, found := m.stdGet("", id); !found || r.Version != "1.0.0" {
		t.Fatalf("not installed from the repository: %+v %v", r, found)
	}
	man2, files2 := worldPkg(id, "1.0.1", "")
	m.InstallShipped(repoArchive(t, repo, man2, files2), done)
	r, _ := m.stdGet("", id)
	if r.Version != "1.0.1" {
		t.Fatalf("version %s, want the shipped 1.0.1", r.Version)
	}
	for _, name := range []string{"lines", "notify"} {
		if ok, err := m.mustStd(t).Allowed("W", id, name); err != nil || !ok {
			t.Fatalf("%s not allowed after the upgrade: %v %v", name, ok, err)
		}
	}
}

func repoArchive(t *testing.T, r *stdtest.Repo, manifest string, files map[string]string) []byte {
	t.Helper()
	return r.Archive(manifest, files)
}

// A shipped upgrade stops the copy that is running and runs the new one: the user must not keep the old
// version (and its old page) in memory until the next start.
type unloadCounting struct {
	*fakeTarget
	unloads int
}

func (u *unloadCounting) Unload(r Record, uninstall bool) {
	u.unloads++
	u.fakeTarget.Unload(r, uninstall)
}

func TestInstallShippedRestartsWhatRuns(t *testing.T) {
	m, ft, _, repo := stdSetup(t)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	ut := &unloadCounting{fakeTarget: ft}
	m.o.Target = func(string) Target { return ut }
	done, _ := ok(t)
	man1, f1 := worldPkg(id, "1.0.0", "")
	repo.Add(man1, f1) // the repository has it too, so it can be switched on in W
	m.InstallShipped(repo.Archive(man1, f1), done)
	m.Install(Request{World: "W", Arg: id}, done) // the package runs in W
	if ft.loaded[id] != 1 {
		t.Fatalf("not running: %v", ft.loaded)
	}
	before := ut.unloads
	man2, f2 := worldPkg(id, "1.1.0", "")
	m.InstallShipped(repo.Archive(man2, f2), done)
	if r, _ := m.stdGet("", id); r.Version != "1.1.0" {
		t.Fatalf("version %s", r.Version)
	}
	if ut.unloads <= before || ft.loaded[id] != 1 {
		t.Fatalf("the running copy was not replaced: unloads %d -> %d, loaded %v", before, ut.unloads, ft.loaded)
	}
}

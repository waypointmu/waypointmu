// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"testing"

	"github.com/waypointmu/gmcpkg"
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
	const id = "waypointmu/editor"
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

	// installed once: removed by the player, it stays removed
	m.UninstallEverywhere(id, false, done)
	m.InstallShipped(v1, done)
	if _, found := m.stdGet("", id); found {
		t.Fatal("a removed shipped package came back")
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

// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/gmcpkg"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// trustAsBuiltIn makes the test repository's root the one the client is built with.
func trustAsBuiltIn(t *testing.T, repo *stdtest.Repo) {
	old := pkg.DefaultRoots
	pkg.DefaultRoots = []gmcpkg.Object{repo.Root}
	t.Cleanup(func() { pkg.DefaultRoots = old })
}

// A package WaypointMU signed holds what it declares without a question, installed from the registry too; a
// "no" of the player's stays; other signers, unsigned files and a root that is not built in ask as before.
func TestSignedByWaypointMU(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	const id = "c/waypointmu/vitals"
	man, files := worldPkg(id, "1.0.0", "")
	man = `{"format":1,"id":"` + id + `","kind":"world","version":"1.0.0","title":"Vitals","scope":"world",
"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
"permissions":[{"name":"input","reason":"r"},{"name":"send","reason":"r"}],
"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`
	repo.Add(man, files)
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: id}, done)
	r, found := m.stdGet("W", id)
	if !found {
		t.Fatal("not installed")
	}
	g := m.mustStd(t)
	for _, n := range []string{"input", "send"} { // as if the install had recorded no answer
		if err := g.SetGrant("W", id, "W", n, nil); err != nil {
			t.Fatal(err)
		}
		_ = g.SetGrant("W", id, "*", n, nil)
	}
	if m.SignedByWaypointMU(r) {
		t.Fatal("a root that is not the built-in one made it WaypointMU's")
	}
	if m.stdMay(g, "W", id, "input") {
		t.Fatal("held without a grant")
	}

	trustAsBuiltIn(t, repo)
	asked := len(a.list)
	if !m.SignedByWaypointMU(r) || !m.stdMay(g, "W", id, "input") || !m.stdAskUse("W", id, "input") {
		t.Fatalf("not held: %+v", r.Path)
	}
	p := m.stdPrincipal("W", id)
	if d, _ := m.Decide(p, perm.PlayerInput); d != perm.Allow {
		t.Fatal(d)
	}
	if len(a.list) != asked {
		t.Fatal("asked: " + a.last())
	}
	// not what it did not declare
	if m.stdMay(g, "W", id, "lines") {
		t.Fatal("holds what it never asked for")
	}
	// switched off stays off
	if _, err := m.stdGrant("W", id, "input", false); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Decide(p, perm.PlayerInput); d != perm.Deny || m.stdMay(g, "W", id, "input") || !m.stdMay(g, "W", id, "send") {
		t.Fatal("a no was not kept:", d)
	}
	if _, signed, off, _ := m.DeclaredPermissions(id); !signed || len(off) > 1 {
		t.Fatal(signed, off)
	}

	// the same release recorded under any other trust asks
	for _, path := range []gmcpkg.Path{gmcpkg.Scanned, gmcpkg.DataOnly, gmcpkg.FileAuthor, gmcpkg.Game, gmcpkg.Developer} {
		x := r
		x.Path = path
		if m.SignedByWaypointMU(x) {
			t.Error(path)
		}
	}
	other := r
	other.ID = "dev/someone/vitals"
	if m.SignedByWaypointMU(other) {
		t.Error("another namespace")
	}
}

// A file that claims a WaypointMU id without WaypointMU's signature is not installed at all.
func TestUnsignedClaimOfOurNameIsRefused(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	trustAsBuiltIn(t, repo)
	repo.Add(worldPkg("c/waypointmu/other", "1.0.0", ""))
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	man, files := worldPkg("c/waypointmu/forged", "1.0.0", "")
	file := stdtest.File(t, key, "forged.mudcpk", man, files)
	m.Install(Request{World: "W", Arg: file}, func(string, error) {})
	if r, found := m.stdGet("W", "c/waypointmu/forged"); found && m.SignedByWaypointMU(r) {
		t.Fatalf("trusted: %+v", r.Path)
	}
}

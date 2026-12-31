// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"

	"github.com/waypointmu/waypointmu/perm"
)

const officialExt = "c/waypointmu/layouts"

func officialManifest(id, version string) (string, map[string]string) {
	return `{"format":1,"id":"` + id + `","kind":"extension","version":"` + version + `","title":"Layouts","scope":"global",
"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
"permissions":[{"name":"waypointmu-engine/ui:worlds","reason":"r"},{"name":"waypointmu-engine/worlds:session","reason":"r"}],
"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "x = 1"}
}

// Installed from the repository, with nothing shipped, a package WaypointMU signed is official: it may
// hold what is for official extensions only. It holds nothing it did not declare, another namespace and
// a root that is not built in get nothing, and a revoked key stops it.
func TestSignedPackageIsOfficial(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	repo.Add(officialManifest(officialExt, "1.0.0"))
	done, _ := ok(t)
	m.Install(Request{Arg: officialExt}, done)
	r, found := m.stdGet("", officialExt)
	if !found {
		t.Fatal("not installed")
	}
	if err := m.mustStd(t).SetClientWide(officialExt, true); err != nil {
		t.Fatal(err)
	}
	m.stdChanged()
	load := func() gmcpkg.Loaded {
		l, err := m.mustStd(t).Load("", officialExt)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if m.Official(load()) {
		t.Fatal("official under a root that is not built in")
	}
	trustAsBuiltIn(t, repo)
	if len(m.o.Std.Shipped) != 0 || !m.Official(load()) || !m.stdPrincipal("", officialExt).Official {
		t.Fatalf("not official: %+v", r.Path)
	}
	if m.partOfProduct(r) {
		t.Fatal("counted as built in")
	}
	p, asked := m.stdPrincipal("", officialExt), len(a.list)
	for _, c := range []perm.Capability{perm.UIWorlds, perm.WorldsSession} {
		if d, _ := m.Decide(p, c); d != perm.Allow {
			t.Error(c, d)
		}
	}
	if d, _ := m.Decide(p, perm.SessionReconnect); d == perm.Allow {
		t.Error("holds what it never declared")
	}
	if len(a.list) != asked {
		t.Error("asked: " + a.last())
	}

	other := r
	other.ID = "c/someone/layouts"
	if m.officialRecord(other) {
		t.Error("another namespace is official")
	}

	m.mustStd(t)
	repo.RevokeSole()
	repo.PublishTrust(time.Now())
	if _, err := m.RefreshTrust(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.RecheckTrust()
	if l := load(); l.RunsCode || m.Official(l) || !strings.Contains(l.Why, "revoked") {
		t.Fatalf("a revoked key still runs: %v %q", l.RunsCode, l.Why)
	}
}

// An installed package outlives its certificate; going back to an older signed
// release is asked, with a warning, and declined leaves the newer one.
func TestOfficialExpiryAndOlderRelease(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	trustAsBuiltIn(t, repo)
	repo.Add(officialManifest(officialExt, "1.0.0"))
	repo.Add(officialManifest(officialExt, "1.1.0"))
	old := repo.Archive(officialManifest(officialExt, "1.0.0"))
	done, _ := ok(t)
	m.Install(Request{Arg: officialExt}, done)
	file := filepath.Join(t.TempDir(), "old.mudcpk")
	if err := os.WriteFile(file, old, 0o600); err != nil {
		t.Fatal(err)
	}
	a.yes = false
	m.Install(Request{Arg: file}, func(string, error) {})
	if r, _ := m.stdGet("", officialExt); r.Version != "1.1.0" {
		t.Fatal("went back without a yes: " + r.Version)
	}
	if !strings.Contains(a.last(), "older release of it runs with the same trust") {
		t.Error("no warning: " + a.last())
	}

	// after the certificates have run out: what is installed is judged again at load
	g := m.mustStd(t)
	r, _ := m.stdGet("", officialExt)
	l, err := g.Load("", officialExt)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Official(l) || !r.RunApproved {
		t.Fatal("not official or not approved in date")
	}
	m.o.Now = func() time.Time { return time.Now().AddDate(2, 0, 0) }
	m.std.g = nil
	m.stdChanged()
	l, err = m.mustStd(t).Load("", officialExt)
	// an expired certificate does not stop what the player had installed; it stops new installs
	if err != nil || !m.Official(l) {
		t.Fatal("stopped by expiry:", l.Why, err)
	}
}

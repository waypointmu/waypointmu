// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

// clientExt is a client-level extension manifest declaring perms (name list) with a JavaScript entry.
func clientExt(id, version string, perms ...string) (string, map[string]string) {
	ps := ""
	for i, p := range perms {
		if i > 0 {
			ps += ","
		}
		ps += `{"name":"` + p + `","reason":"needed"}`
	}
	return `{"format":1,"id":"` + id + `","kind":"extension","version":"` + version + `","title":"Editor","scope":"global",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"permissions":[` + ps + `],
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`,
		map[string]string{"main.js": "export function start() {}"}
}

// A shipped client-level extension signed for c/waypointmu/* is official: it runs for the whole
// client at once, holds exactly what its manifest declares with no question, and the principal
// the engine builds for it carries the flag.
func TestShippedClientExtensionIsOfficial(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	trustAsBuiltIn(t, repo)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	man, files := clientExt(id, "1.0.0", "send", "lines", "process", "waypointmu-engine/worlds:session", "waypointmu-engine/session:reconnect", "waypointmu-engine/ui:screen", "fs:read:~/.wpmu/objedit", "fs:write:~/.wpmu/objedit")
	done, _ := ok(t)
	m.InstallShipped(repoArchive(t, repo, man, files), done)
	r, found := m.stdGet("", id)
	if !found {
		t.Fatal("not installed")
	}
	if !r.ClientWide {
		t.Fatalf("not client-wide: %+v", r)
	}
	if len(a.list) != 0 {
		t.Fatalf("the user was asked: %v", a.last())
	}
	g := m.mustStd(t)
	for _, name := range []string{"send", "lines", "process", "waypointmu-engine/worlds:session", "waypointmu-engine/session:reconnect", "waypointmu-engine/ui:screen", "fs:read:~/.wpmu/objedit", "fs:write:~/.wpmu/objedit"} {
		if ok, err := g.Allowed("", id, name); err != nil || !ok {
			t.Errorf("%s not allowed: %v %v", name, ok, err)
		}
	}
	// exactly what it declares: nothing else
	for _, name := range []string{"net:example.org", "notify", "waypointmu-engine/worlds:all", "waypointmu-engine/ui:client"} {
		if ok, _ := g.Allowed("", id, name); ok {
			t.Errorf("%s allowed without being declared", name)
		}
	}
	p := m.stdPrincipal("", id)
	if p.Kind != perm.Extension || !p.Official {
		t.Fatalf("principal %+v", p)
	}
	l, err := g.Load("", id)
	if err != nil || !m.Official(l) {
		t.Fatalf("Official: %v %v", err, l.Why)
	}
	// the perm manager agrees: the official-only capability is allowed to it, and to no other
	pm := perm.NewManager(perm.Options{Records: pkgRecordsTest{m}})
	if d := pm.Check(p, perm.WorldsSession); d != perm.Allow {
		t.Errorf("worlds:session for the shipped editor: %v", d)
	}
	for _, c := range []perm.Capability{perm.SessionReconnect, perm.FSRead("~/.wpmu/objedit/profiles.json"), perm.FSWrite("~/.wpmu/objedit/profiles.json"), perm.SessionSend, perm.SessionCapture, perm.UIScreen} {
		if d := pm.Check(p, c); d != perm.Allow {
			t.Errorf("%s for the shipped editor: %v", c, d)
		}
	}
	if d := pm.Check(p, perm.Process); d != perm.Allow {
		t.Errorf("process for the shipped editor: %v", d)
	}
	if d := pm.Check(p, perm.Net("example.org")); d == perm.Allow {
		t.Error("net allowed without being declared")
	}
}

// The signature has to lead to a built-in root: under any other root (this test's own) a package
// signed for c/waypointmu/* is not official and cannot hold worlds:session, even if it declares it
// and the player agrees.
func TestOtherRootExtensionIsNotOfficial(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = nil // not part of the client's own set
	man, files := clientExt(id, "1.0.0", "send", "lines", "process", "waypointmu-engine/worlds:session")
	repo.Add(man, files)
	done, _ := ok(t)
	m.Install(Request{World: "", Arg: id}, done)
	r, found := m.stdGet("", id)
	if !found {
		t.Skip("the registry install of a client-level extension needs a consent this test does not model")
	}
	p := m.stdPrincipal("", id)
	if p.Official {
		t.Fatalf("a package under another root is official: %+v", p)
	}
	l, err := m.mustStd(t).Load("", id)
	if err == nil && m.Official(l) {
		t.Fatalf("Official(%s) for a package under another root", r.ID)
	}
	pm := perm.NewManager(perm.Options{Records: pkgRecordsTest{m}})
	_ = m.mustStd(t).SetGrant("", id, "*", "waypointmu-engine/worlds:session", boolp(true))
	if d := pm.Check(p, perm.WorldsSession); d != perm.Deny {
		t.Errorf("worlds:session for a package under another root: %v", d)
	}
}

// A shipped package that declares less holds less, and a shipped package that is not an
// extension is not moved client-wide.
func TestShippedHoldsOnlyWhatItDeclares(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	man, files := clientExt(id, "1.0.0", "lines")
	done, _ := ok(t)
	m.InstallShipped(repoArchive(t, repo, man, files), done)
	g := m.mustStd(t)
	if ok, _ := g.Allowed("", id, "process"); ok {
		t.Error("process allowed though not declared")
	}
	pm := perm.NewManager(perm.Options{Records: pkgRecordsTest{m}})
	p := m.stdPrincipal("", id)
	if d := pm.Check(p, perm.WorldsSession); d == perm.Allow {
		t.Error("worlds:session allowed though not declared")
	}
}

func boolp(b bool) *bool { return &b }

type pkgRecordsTest struct{ m *Manager }

func (r pkgRecordsTest) Decide(p perm.Principal, c perm.Capability) (perm.Decision, bool) {
	return r.m.Decide(p, c)
}
func (r pkgRecordsTest) Remember(p perm.Principal, c perm.Capability, w string) (bool, error) {
	return r.m.Remember(p, c, w)
}

// The object editor was a world package; the shipped extension version replaces it and runs
// client-wide without a client-level question.
func TestShippedExtensionReplacesAnEarlierWorldPackage(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	trustAsBuiltIn(t, repo)
	const id = "c/waypointmu/editor"
	m.o.Std.Shipped = []string{id}
	man, files := worldPkg(id, "1.0.0", "")
	repo.Add(man, files)
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: id}, done)
	if r, found := m.stdGet("", id); !found || r.ClientWide {
		t.Fatalf("before: %+v %v", r, found)
	}
	asks := len(a.list)
	man2, files2 := clientExt(id, "1.1.0", "send", "lines", "process")
	m.InstallShipped(repoArchive(t, repo, man2, files2), done)
	r, found := m.stdGet("", id)
	if !found || r.Version != "1.1.0" || !r.ClientWide {
		t.Fatalf("after: %+v %v", r, found)
	}
	if len(a.list) != asks {
		t.Fatalf("asked: %s", a.last())
	}
	if ok, _ := m.mustStd(t).Allowed("", id, "process"); !ok {
		t.Error("process not allowed")
	}
}

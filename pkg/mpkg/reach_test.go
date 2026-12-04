// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// buildScopedWPK packs a world package whose manifest declares scope.
func buildScopedWPK(t *testing.T, id, version string, scope pkg.Scopes) []byte {
	t.Helper()
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "init.lua"), []byte("x = 1"), 0o644)
	data, _, err := pkg.Pack(src, pkg.WPKManifest{ID: id, Version: version, Kind: "world-package", Lang: "lua", Entry: "init.lua", Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func commitScoped(t *testing.T, m *Manager, q Request, id, version string, scope pkg.Scopes) error {
	t.Helper()
	data := buildScopedWPK(t, id, version, scope)
	wr := &wpkRelease{signer: "k1", rel: pkg.Release{Version: version, URL: "https://x/" + id + ".wpk", SHA256: sumOf(data)}}
	wr.entry.ID = id
	done, _, gotErr := finish(t)
	m.commitWPK(q, wr, data, done)
	return *gotErr
}

// The manifest's scope (25 2.1, string or list) is read at install and stored on the library
// entry; a package that runs client-wide only is not installed into a world.
func TestManifestScopeAtInstall(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	if err := commitScoped(t, m, Request{World: "W"}, "plain", "1", nil); err != nil {
		t.Fatal(err)
	}
	if e, _ := m.Library().Entry("plain"); e.Scope != ScopeWorld || strings.Join(e.Scopes, ",") != "world" {
		t.Errorf("plain: %q %v", e.Scope, e.Scopes)
	}
	if err := commitScoped(t, m, Request{World: "W"}, "both", "1", pkg.Scopes{"global", "world"}); err != nil {
		t.Fatal(err)
	}
	if e, _ := m.Library().Entry("both"); e.Scope != ScopeWorld || strings.Join(e.Scopes, ",") != "global,world" {
		t.Errorf("both, installed in a world: %q %v", e.Scope, e.Scopes)
	}
	err := commitScoped(t, m, Request{World: "W"}, "clientonly", "1", pkg.Scopes{"global"})
	if err == nil || !strings.Contains(err.Error(), "client-wide only") {
		t.Fatalf("global-only into a world: %v", err)
	}
	if _, ok := m.Get("W", "clientonly"); ok {
		t.Error("activated in W")
	}
	// into the library only: its default scope, still waiting for the client-level approval
	if err := commitScoped(t, m, Request{LibraryOnly: true}, "clientonly", "1", pkg.Scopes{"global"}); err != nil {
		t.Fatal(err)
	}
	e, _ := m.Library().Entry("clientonly")
	if e.Scope != ScopeGlobal || !e.GlobalApproved.IsZero() {
		t.Errorf("library only: %+v", e)
	}
	if err := m.ActivateGlobal("clientonly"); err == nil {
		t.Error("client-wide without approval")
	}
	done, _, gotErr := finish(t)
	m.Activate("W", "clientonly", ActivateOptions{}, done)
	if *gotErr == nil || !strings.Contains((*gotErr).Error(), "client-wide only") {
		t.Errorf("activated in a world: %v", *gotErr)
	}
	if err := commitScoped(t, m, Request{LibraryOnly: true}, "bad", "1", pkg.Scopes{"everywhere"}); err == nil {
		t.Error("invalid scope accepted")
	}
	// an update that no longer runs in worlds moves to global and waits for approval (7.4)
	if err := commitScoped(t, m, Request{LibraryOnly: true}, "plain", "2", pkg.Scopes{"global"}); err != nil {
		t.Fatal(err)
	}
	if e, _ := m.Library().Entry("plain"); e.Scope != ScopeGlobal || !e.GlobalApproved.IsZero() || e.AllowsScope(ScopeWorld) {
		t.Errorf("narrowed update: %+v", e)
	}
}

// Confinement and principals come from the activation (25 3.5): a package in a world context is
// that world's package, confined to it; one the user made client-wide and approved is a global
// principal in the global context; the user's own scripts are neither.
func TestPrincipalsFromActivations(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "gui", "1"))
	install(t, m, "W", writePack(t, "theme", "1"))
	if !Confined("W", "pkg:gui") || !m.Confined("W", "pkg:theme") {
		t.Error("world packages not confined")
	}
	if Confined("W", "my-script") || Confined("W", "") || Confined("", "pkg:gui") {
		t.Error("confined the user's scripts or the global context")
	}
	p := m.Principal("W", "pkg:gui")
	if p.Kind != perm.WorldPkg || p.World != "W" || p.ID != "gui" || p.Hash == "" || p.Pushed {
		t.Errorf("world package: %+v", p)
	}
	if p := m.Principal("W", "aliases.lua"); p.Kind != perm.User || p.World != "W" || p.ID != "aliases.lua" {
		t.Errorf("user: %+v", p)
	}
	// not client-wide: in the global context it is still a world package (no Client reach)
	if p := m.Principal("", "pkg:theme"); p.Kind != perm.WorldPkg || p.World != "" {
		t.Errorf("unapproved global: %+v", p)
	}
	done, msg, gotErr := finish(t)
	m.Rescope("theme", ScopeGlobal, true, nil, done)
	if *gotErr != nil || !strings.Contains(*msg, "stopped in W") {
		t.Fatalf("rescope: %q %v", *msg, *gotErr)
	}
	p = m.Principal("", "pkg:theme")
	if p.Kind != perm.Extension || p.World != "" || p.ID != "theme" || p.Hash == "" {
		t.Errorf("client-wide: %+v", p)
	}
	// a world package asking for a Client capability is denied without a prompt (7.1 row 2);
	// the client-wide one is not denied outright (its manifest and approval decide)
	pm := perm.NewManager(perm.Options{})
	if d := pm.Check(m.Principal("W", "pkg:gui"), perm.WorldsAll); d != perm.Deny {
		t.Errorf("world package worlds:all: %v", d)
	}
	if d := pm.Check(p, perm.WorldsAll); d == perm.Allow {
		t.Errorf("client-wide worlds:all allowed without a manifest: %v", d)
	}
}

// Exclusions of a client-wide or every-world activation (25 1.1, 7.4) are what the port refuses.
func TestExcludedFromActivations(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "theme", "1"))
	if m.Excluded("pkg:theme", "Dune") {
		t.Error("excluded with no client-wide activation")
	}
	done, _, gotErr := finish(t)
	m.Rescope("theme", ScopeGlobal, true, nil, done)
	if *gotErr != nil {
		t.Fatal(*gotErr)
	}
	if m.Excluded("pkg:theme", "Dune") || m.Excluded("pkg:theme", "") {
		t.Error("excluded before exclusion")
	}
	if err := m.SetGlobalExcluded("theme", "Dune", true); err != nil {
		t.Fatal(err)
	}
	// the snapshot is read again when activations.json changes; make sure the mtime moves
	touch(t, m.acts.path)
	if !m.Excluded("pkg:theme", "Dune") || m.Excluded("pkg:theme", "W") || m.Excluded("theme", "Dune") || m.Excluded("my-script", "Dune") {
		t.Error("exclusion")
	}
	_ = m.SetGlobalExcluded("theme", "Dune", false)
	touch(t, m.acts.path)
	if m.Excluded("pkg:theme", "Dune") {
		t.Error("included again but still excluded")
	}
	// an every-world activation (cmcp-0.2) excludes as well
	if err := m.acts.Mutate(func(f *activationsFile) error {
		a := f.put(EveryWorld, "cmcp-0.2")
		a.State, a.Excluded = StateActive, []string{SafeWorld("Dune")}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	touch(t, m.acts.path)
	if !m.Excluded("pkg:cmcp-0.2", "Dune") || m.Excluded("pkg:cmcp-0.2", "W") {
		t.Error("every-world exclusion")
	}
	// narrowing to worlds drops the client-wide activation and its exclusions
	_ = m.SetGlobalExcluded("theme", "Dune", true)
	m.Rescope("theme", ScopeWorld, false, []string{"Dune"}, done)
	if *gotErr != nil {
		t.Fatal(*gotErr)
	}
	touch(t, m.acts.path)
	if m.Excluded("pkg:theme", "Dune") {
		t.Error("world activation refused by an old exclusion")
	}
	if r, ok := m.Get("Dune", "theme"); !ok || !r.Enabled {
		t.Errorf("not active in Dune: %+v", r)
	}
}

func touch(t *testing.T, p string) {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	later := st.ModTime().Add(time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
}

// Rescope only takes scopes the package may take; a game's package stays in its world.
func TestRescopeRefusals(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "theme", "1"))
	done, _, gotErr := finish(t)
	m.Rescope("theme", ScopeGlobal, false, nil, done)
	if *gotErr == nil || !strings.Contains((*gotErr).Error(), "approval") {
		t.Errorf("unapproved: %v", *gotErr)
	}
	if r, _ := m.Get("W", "theme"); !r.Enabled {
		t.Error("left W without approval")
	}
	_ = m.Library().Update("theme", func(e *LibEntry) error { e.Trust = TrustGame; return nil })
	m.Rescope("theme", ScopeGlobal, true, nil, done)
	if *gotErr == nil || !strings.Contains((*gotErr).Error(), "game") {
		t.Errorf("game package: %v", *gotErr)
	}
	m.Rescope("theme", "galaxy", true, nil, done)
	if *gotErr == nil {
		t.Error("unknown scope")
	}
	m.Rescope("nothing", ScopeWorld, true, nil, done)
	if *gotErr == nil {
		t.Error("unknown package")
	}
}

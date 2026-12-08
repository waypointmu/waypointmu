// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/perm"
)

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
	// an every-world activation (a world-scoped extension) excludes as well
	if err := m.acts.Mutate(func(f *activationsFile) error {
		a := f.put(EveryWorld, "map-ext")
		a.State, a.Excluded = StateActive, []string{SafeWorld("Dune")}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	touch(t, m.acts.path)
	if !m.Excluded("pkg:map-ext", "Dune") || m.Excluded("pkg:map-ext", "W") {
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

// An extension whose extension.json makes it a world package (default scope world) and declares a
// Client capability is refused by CheckExtManifest and by /extensions dev, which then keeps the
// development folder it had.
func TestExtensionManifestReach(t *testing.T) {
	write := func(manifest string) string {
		d := t.TempDir()
		_ = os.WriteFile(filepath.Join(d, "extension.json"), []byte(manifest), 0o644)
		return d
	}
	bad := write(`{"id":"x","scope":"world","permissions":["ui:client"]}`)
	good := write(`{"id":"x","permissions":["worlds:all","ui:client"]}`)
	if err := CheckExtManifest("x", bad); !errors.Is(err, perm.ErrWorldClientReach) {
		t.Fatalf("world-scoped extension: %v", err)
	}
	if err := CheckExtManifest("x", good); err != nil {
		t.Fatalf("global extension: %v", err)
	}
	if err := CheckExtManifest("x", t.TempDir()); err != nil {
		t.Fatalf("no manifest: %v", err)
	}
	s := LoadExtSwitches(t.TempDir())
	if err := s.SetDev("x", good); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDev("x", bad); !errors.Is(err, perm.ErrWorldClientReach) {
		t.Fatalf("dev link: %v", err)
	}
	if s.Dev("x") != good {
		t.Errorf("dev folder after a refused link: %q", s.Dev("x"))
	}
}

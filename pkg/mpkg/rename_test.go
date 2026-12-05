// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"testing"
)

// Renaming a world moves its packages (list, data, settings), its exclusions and its resolution
// to the new name; the runtime keeps what it loaded, and a stale folder of the new name is kept
// aside.
func TestRenameWorld(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	install(t, m, "Dune", writePack(t, "theme", "1"))
	if err := installSettingsWPK(t, m, "generic-map", mapSettings, "Dune"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetSettingText("Dune", "generic-map", "room_size", "5"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.DataDir("Dune", "theme"), "notes.txt"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.SetScope("theme", ScopeGlobal, true); err != nil {
		t.Fatal(err)
	}
	if err := m.ActivateGlobal("theme"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetGlobalExcluded("theme", "Dune", true); err != nil {
		t.Fatal(err)
	}
	_ = m.Library().SetAutoAddExcluded("theme", "Dune", true)
	m.Attach("Dune", ft)
	HintOnce(m.o.DataDir, CmcpPackage, "Dune")
	stale := filepath.Join(m.o.DataDir, "packages", "arrakis")
	_ = os.MkdirAll(stale, 0o700)

	if err := m.RenameWorld("Dune", "Arrakis"); err != nil {
		t.Fatal(err)
	}
	if len(m.List("Dune")) != 0 {
		t.Error("the old name kept packages")
	}
	if _, ok := m.Get("Arrakis", "theme"); !ok {
		t.Fatalf("packages did not move: %+v", m.List("Arrakis"))
	}
	if b, err := os.ReadFile(filepath.Join(m.DataDir("Arrakis", "theme"), "notes.txt")); err != nil || string(b) != "kept" {
		t.Errorf("package data did not move: %v", err)
	}
	if v, _, err := m.Setting("Arrakis", "generic-map", "room_size"); err != nil || v != int64(5) {
		t.Errorf("setting did not move: %v %v", v, err)
	}
	if !m.isLoaded("Arrakis", "theme") || m.isLoaded("Dune", "theme") {
		t.Error("what is loaded did not follow")
	}
	if a, _ := m.Activations().Get("", "theme"); !hasKey(a.Excluded, "arrakis") || hasKey(a.Excluded, "dune") {
		t.Errorf("global exclusion did not move: %+v", a)
	}
	e, _ := m.Library().Entry("theme")
	if e.AutoAdd == nil || !hasKey(e.AutoAdd.Excluded, "arrakis") || hasKey(e.AutoAdd.Excluded, "dune") {
		t.Errorf("auto-add exclusion: %+v", e.AutoAdd)
	}
	if _, err := os.Stat(stale + ".replaced-1"); err != nil {
		t.Errorf("the stale folder was not kept aside: %v", err)
	}
	if HintOnce(m.o.DataDir, CmcpPackage, "Arrakis") {
		t.Error("a hint given before the rename is given again")
	}
	// a fresh manager reads it all from disk under the new name
	m2 := NewManager(Options{DataDir: m.o.DataDir})
	if _, ok := m2.Get("Arrakis", "theme"); !ok {
		t.Error("not persisted under the new name")
	}
	if v, _, err := m2.Setting("Arrakis", "generic-map", "room_size"); err != nil || v != int64(5) {
		t.Errorf("setting not persisted: %v %v", v, err)
	}
	if err := m.RenameWorld("x:1 @relay", "y"); err == nil {
		t.Error("an attached world was renamed")
	}
}

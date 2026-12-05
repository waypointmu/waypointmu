// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"os"
	"testing"
	"time"
)

// A renamed world keeps its menus (and the focus) and its saved layouts.
func TestRenameWorldMenusAndLayouts(t *testing.T) {
	m, a, _, _ := newMenus(t)
	id, _, err := a.Append(Command{Owner: "pkg:map", Package: "map", Name: "Show map", MenuPath: "Map"})
	if err != nil {
		t.Fatal(err)
	}
	m.SetFocus("Achaea")
	m.RenameWorld("Achaea", "Haven")
	if m.World("Achaea") != nil || m.World("Haven") != a || m.Focus() != "Haven" {
		t.Fatal("the set did not move")
	}
	if c, _ := a.Get(id); c.World != "Haven" {
		t.Errorf("command keeps its old world: %+v", c)
	}
	if mm := m.Model(); mm.Tools == nil || mm.Tools.Title != "Haven" {
		t.Errorf("tools: %+v", mm.Tools)
	}
	if id2, _ := a.Add(Command{Owner: "pkg:map", Package: "map", Name: "Hide map", MenuPath: "Map"}); id2 == 0 {
		t.Fatal("add after rename")
	} else if c, _ := a.Get(id2); c.World != "Haven" {
		t.Errorf("new command tagged %q", c.World)
	}

	dir := t.TempDir()
	p := &Profile{}
	p.DockTo("client/devtools", "right", Depth{Frac: 0.4})
	if err := SaveProfile(LayoutPath(dir, "Achaea"), "Achaea", DefaultProfile, "tui", p, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(dir+"/"+LayoutsDir, 0o700)
	_ = os.WriteFile(LayoutPath(dir, "Haven"), []byte("{}"), 0o600) // a deleted world's
	if err := RenameLayouts(dir, "Achaea", "Haven"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(LayoutPath(dir, "Achaea")); !os.IsNotExist(err) {
		t.Error("old file left")
	}
	f, err := ReadLayouts(LayoutPath(dir, "Haven"))
	if err != nil || f.World != "Haven" {
		t.Fatalf("renamed file: %+v %v", f, err)
	}
	if e, _, _, _, ok := LoadProfile(LayoutPath(dir, "Haven"), DefaultProfile, "tui").Where("client/devtools"); !ok || e != "right" {
		t.Error("layout lost")
	}
	if _, err := os.Stat(LayoutPath(dir, "Haven") + ".replaced-1"); err != nil {
		t.Error("stale file not kept aside")
	}
	if err := RenameLayouts(dir, "nosuch", "x"); err != nil {
		t.Fatal(err)
	}
}

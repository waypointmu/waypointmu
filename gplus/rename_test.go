// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"os"
	"slices"
	"testing"
)

func TestSetLayoutMode(t *testing.T) {
	e, w, h := newWorld(t, guiCaps, t.TempDir(), fixture())
	w.SetPlaces(aboard)
	if m := w.Model(); m.Presentation != Immersive {
		t.Fatalf("presentation %q", m.Presentation)
	}
	n := h.changed
	e.SetLayoutMode(Widgets)
	if h.changed == n {
		t.Fatal("not told")
	}
	if m := w.Model(); m.Presentation != Widgets {
		t.Fatalf("presentation %q after widgets", m.Presentation)
	}
	e.SetLayoutMode("nonsense")
	if m := w.Model(); m.Presentation != Immersive {
		t.Fatalf("presentation %q after nonsense", m.Presentation)
	}
}

func TestEngineRename(t *testing.T) {
	data := t.TempDir()
	e, w, _ := newWorld(t, guiCaps, data, fixture())
	w.SetPlaces(aboard)
	if err := w.SetView(TextOnly); err != nil {
		t.Fatal(err)
	}
	// "ship" is the world's name, "s1" its session
	if err := e.Rename("ship", "boat"); err != nil {
		t.Fatal(err)
	}
	if w.Name() != "boat" || w.Session() != "s1" {
		t.Fatalf("name %q session %q", w.Name(), w.Session())
	}
	if _, err := os.Stat(ChoicesPath(data, "ship")); err == nil {
		t.Fatal("the old file is still there")
	}
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ChoicesPath(data, "ship")); err == nil {
		t.Fatal("the old file was written again")
	}
	if _, err := os.Stat(ChoicesPath(data, "boat")); err != nil {
		t.Fatal(err)
	}
	// a file already under the new name is kept aside
	if err := os.WriteFile(ChoicesPath(data, "raft"), []byte(`{"format":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.Rename("boat", "raft"); err == nil {
		t.Fatal("no word of the file kept aside")
	}
	if _, err := os.Stat(ChoicesPath(data, "raft") + ".old-1"); err != nil {
		t.Fatal(err)
	}
	// where the world's name is the session id, the id follows
	w2 := e.Open("pier", "pier", "mud.example.org:4000")
	if err := e.Rename("pier", "dock"); err != nil {
		t.Fatal(err)
	}
	if got, ok := e.World("dock"); !ok || got != w2 || w2.Session() != "dock" || w2.Name() != "dock" {
		t.Fatal("session not moved")
	}
}

// A compact window shows widgets where a wide one shows the screen, and keeps the choice.
func TestCompactWindow(t *testing.T) {
	e, w, _ := newWorld(t, guiCaps, t.TempDir(), fixture())
	w.SetPlaces(aboard)
	if err := w.SetView(Immersive); err != nil {
		t.Fatal(err)
	}
	compact := guiCaps
	compact.Compact = true
	e.SetCaps(compact)
	m := w.Model()
	if m.Presentation != Widgets || m.Chosen != Immersive || slices.Contains(m.Available, Immersive) {
		t.Fatalf("compact: %q, chosen %q, available %v", m.Presentation, m.Chosen, m.Available)
	}
	e.SetCaps(guiCaps)
	if m := w.Model(); m.Presentation != Immersive {
		t.Fatalf("wide again: %q", m.Presentation)
	}
}

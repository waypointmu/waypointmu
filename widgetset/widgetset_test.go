// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

type fakeHost struct {
	loaded map[string]bool // world + " " + path
	worlds []string
}

func (h *fakeHost) LoadScript(w, p string) error   { h.loaded[w+" "+p] = true; return nil }
func (h *fakeHost) UnloadScript(w, p string)       { delete(h.loaded, w+" "+p) }
func (h *fakeHost) ScriptLoaded(w, p string) bool  { return h.loaded[w+" "+p] }
func (h *fakeHost) Packages() *mpkg.Manager        { return nil }
func (h *fakeHost) Worlds() []string               { return h.worlds }

func newSet(t *testing.T) (*Set, *fakeHost, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "js"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "js", "hp.js")
	if err := os.WriteFile(p, []byte("export function start(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{loaded: map[string]bool{}, worlds: []string{"A", "B"}}
	s := New(dir, FrontGUI, h)
	d := Def{ID: "hp", Name: "Health", Suggest: []string{"Char.Vitals"}}
	s.Target(&d, "hp.js")
	if err := s.Define(d, ""); err != nil {
		t.Fatal(err)
	}
	return s, h, p
}

func TestOffIsNotLoaded(t *testing.T) {
	s, h, p := newSet(t)
	s.Sync("A")
	if len(h.loaded) != 0 {
		t.Fatalf("a widget that is off was loaded: %v", h.loaded)
	}
	if _, err := s.On("A", "hp", false); err != nil {
		t.Fatal(err)
	}
	if !h.loaded["A "+p] || h.loaded["B "+p] {
		t.Fatalf("on in A: %v", h.loaded)
	}
	// another client, or this one after a restart, loads it before the world connects
	h2 := &fakeHost{loaded: map[string]bool{}}
	New(s.dir, FrontGUI, h2).Sync("A")
	if !h2.loaded["A "+p] {
		t.Fatal("not loaded at the next start")
	}
	if _, err := s.Off("A", "hp", false); err != nil {
		t.Fatal(err)
	}
	if len(h.loaded) != 0 {
		t.Fatalf("off left it loaded: %v", h.loaded)
	}
}

func TestAllWorldsAndExceptions(t *testing.T) {
	s, h, p := newSet(t)
	if _, err := s.On("A", "hp", true); err != nil {
		t.Fatal(err)
	}
	if !h.loaded["A "+p] || !h.loaded["B "+p] {
		t.Fatalf("%v", h.loaded)
	}
	if _, err := s.Off("B", "hp", false); err != nil {
		t.Fatal(err)
	}
	s.Sync("B")
	if h.loaded["B "+p] || !h.loaded["A "+p] {
		t.Fatalf("except B: %v", h.loaded)
	}
	if _, err := s.Off("", "hp", true); err != nil {
		t.Fatal(err)
	}
	if len(h.loaded) != 0 {
		t.Fatalf("%v", h.loaded)
	}
}

func TestGameOnlySuggests(t *testing.T) {
	s, h, _ := newSet(t)
	if got := s.Saw("A", "Room.Info"); len(ownDefs(got)) != 0 {
		t.Fatalf("%v", got)
	}
	got := ownDefs(s.Saw("A", "Char.Vitals"))
	if len(got) != 1 || got[0].ID != "hp" {
		t.Fatalf("%v", got)
	}
	if again := s.Saw("A", "Char.Vitals.More"); len(again) != 0 {
		t.Fatal("suggested twice")
	}
	if got := s.Saw("A", "/etc/evil.js"); len(got) != 0 || len(h.loaded) != 0 {
		t.Fatal("a message defined or loaded something")
	}
	l, _ := s.List("A")
	l = own(l)
	if len(l) != 1 || !l[0].Suggested || l[0].Enabled {
		t.Fatalf("%+v", l)
	}
	if l, _ := s.List("B"); l[0].Suggested {
		t.Fatal("suggested in a world whose game never sent it")
	}
}

func TestCommandNeedsTyping(t *testing.T) {
	s, h, _ := newSet(t)
	var out []string
	say := func(l string) { out = append(out, l) }
	if ok, _ := s.Command("A", "on hp", func() bool { return false }, say); !ok || len(h.loaded) != 0 {
		t.Fatalf("a macro switched a widget on: %v %v", out, h.loaded)
	}
	if ok, _ := s.Command("A", "move hp left", func() bool { return true }, say); ok {
		t.Fatal("took a placing word")
	}
	s.Command("A", "on hp", func() bool { return true }, say)
	if len(h.loaded) != 1 {
		t.Fatalf("%v", out)
	}
	s.Command("A", "delete hp", func() bool { return true }, say)
	if len(h.loaded) != 0 {
		t.Fatal("delete left it loaded")
	}
	if _, ok := s.Get("hp"); ok {
		t.Fatal(strings.Join(out, "\n"))
	}
}

func TestUse(t *testing.T) {
	s, h, _ := newSet(t)
	if err := s.Use("A", "hp", false); err == nil || len(h.loaded) != 0 {
		t.Fatal("a package's code switched a widget on")
	}
	if err := s.Use("A", "hp", true); err != nil || len(h.loaded) != 1 {
		t.Fatal(err)
	}
}

func TestDefineRefuses(t *testing.T) {
	s, _, p := newSet(t)
	for _, d := range []Def{{ID: "x"}, {ID: "x", Script: "/no/such.js"}, {ID: "x", Script: p, Package: "dev/a/b"}, {ID: "on", Script: p}, {ID: "hp", Script: p}} {
		if err := s.Define(d, ""); err == nil {
			t.Errorf("accepted %+v", d)
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// switchTarget is a world whose Lua runs native until the manager asks for Mudlet mode.
type switchTarget struct {
	*fakeTarget
	on bool
}

func (s *switchTarget) Mudlet() bool { return s.on }

func TestInstallTurnsOnMudletMode(t *testing.T) {
	dir := t.TempDir()
	st := &switchTarget{fakeTarget: &fakeTarget{loaded: map[string]int{}}}
	var m *Manager
	asked := 0
	refuse := false
	m = NewManager(Options{DataDir: dir, Asker: answer(false), Target: func(string) Target { return st },
		MudletMode: func(world string) bool {
			asked++
			if refuse || !m.WantsMudlet(world) {
				return false
			}
			st.on = true
			m.Attach(world, st) // what a new Mudlet layer does
			return true
		}})
	src := filepath.Join(t.TempDir(), "pack.mpackage")
	if err := os.WriteFile(src, makeZip(t, map[string]string{"config.lua": "mpackage='pack'", "pack.xml": sampleXML}), 0o644); err != nil {
		t.Fatal(err)
	}
	var msg string
	var gotErr error
	// the request's own asker answers, not the manager's (which refuses)
	m.Install(Request{World: "W", Arg: src, Asker: answer(true)}, func(s string, err error) { msg, gotErr = s, err })
	if gotErr != nil || !strings.Contains(msg, "now runs Mudlet mode") {
		t.Fatalf("install: %q %v", msg, gotErr)
	}
	if asked != 1 || st.loaded["pack"] != 1 || len(st.events) != 1 || st.events[0] != "install pack" {
		t.Fatalf("asked %d, loaded %v, events %v", asked, st.loaded, st.events)
	}
	if r, _ := m.Get("W", "pack"); !r.Enabled || !m.WantsMudlet("W") {
		t.Fatalf("record: %+v", r)
	}
	// a world whose player chose native Lua: the package waits, enabled
	refuse = true
	st.on = false
	m.Install(Request{World: "V", Arg: src, Asker: answer(true)}, func(s string, err error) { msg, gotErr = s, err })
	if gotErr != nil || !strings.Contains(msg, "does not run Mudlet mode") {
		t.Fatalf("native world: %q %v", msg, gotErr)
	}
	if r, _ := m.Get("V", "pack"); !r.Enabled {
		t.Fatalf("record: %+v", r)
	}
	// enabling it once allowed switches the world and loads the package once
	refuse = false
	st.loaded = map[string]int{}
	if msg, err := m.Enable("V", "pack"); err != nil || st.loaded["pack"] != 1 {
		t.Fatalf("enable: %q %v %v", msg, err, st.loaded)
	}
}

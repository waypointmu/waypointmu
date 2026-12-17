// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ui/wm"
)

// A world renamed while connected keeps its connection; the window is told to move the tab before
// the session is published under its new id; packages, worldsets and layouts follow; a taken name
// is refused.
func TestRenameConnectedWorld(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has(info.ID + "|game|Welcome to the test game.") })
	if _, err := e.Connect(WorldSpec{Name: "other", Host: "127.0.0.1", Port: closedPort(t)}); err != nil {
		t.Fatal(err)
	}
	_ = e.Do(func() {
		_ = os.MkdirAll(e.pkgManager().DataDir(info.ID, "mapper"), 0o700)
		set := scriptSettings{e}
		_ = set.book().Set(info.ID, "ui_place", "deny")
		p := &wm.Profile{}
		p.DockTo("client/devtools", "right", wm.Depth{Frac: 0.4})
		_ = wm.SaveProfile(e.layoutsPath(info.ID), info.ID, wm.DefaultProfile, "gui", p, nil, time.Now())
	})
	if err := e.RenameWorld(info.ID, "other"); err != ErrRenameExists {
		t.Fatalf("a taken name: %v", err)
	}
	if err := e.RenameWorld(info.ID, "bridge"); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "published", func() bool { return order(r, "session", "id", "bridge") >= 0 })
	ren, pub := order(r, "session-renamed", "to", "bridge"), order(r, "session", "id", "bridge")
	if ren < 0 || pub < 0 || ren > pub {
		t.Fatalf("session-renamed at %d, session at %d:\n%s", ren, pub, r.dump())
	}
	ss, _ := e.Sessions()
	found := false
	for _, s := range ss {
		if s.ID == info.ID {
			t.Fatal("the old id is still a session")
		}
		if s.ID == "bridge" && s.State == "connected" && s.Name == "bridge" {
			found = true
		}
	}
	if !found {
		t.Fatalf("sessions %+v", ss)
	}
	if !e.Send("bridge", "look") {
		t.Fatal("send under the new name failed")
	}
	eventually(t, r, "look answered", func() bool { return r.has("bridge|game|You see a viewscreen.") })
	_ = e.Do(func() {
		if _, err := os.Stat(e.pkgManager().DataDir("bridge", "mapper")); err != nil {
			t.Errorf("package data did not move: %v", err)
		}
		if v, _ := (scriptSettings{e}).book().Setting("bridge", "ui_place"); v != "deny" {
			t.Errorf("worldset %q", v)
		}
	})
	if _, err := os.Stat(filepath.Join(e.data, "panel-layouts")); err == nil {
		if e, _, _, _, ok := wm.LoadProfile(e.layoutsPath("bridge"), wm.DefaultProfile, "gui").Where("client/devtools"); !ok || e != "right" {
			t.Error("the panel layout did not move")
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// The showcase's Combat scene through the real engine (what the desktop app runs): three packages' windows and a named
// layout that puts all of them on the right edge. waypoint-mapper opens its window with dock "right" and names no
// surface; that window once opened as a tile, taking half the game text, and the layout's edges never applied to it.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

func TestAWindowThatNamesADockEdgeIsDocked(t *testing.T) {
	_, port := startLoginGame(t)
	home, data := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Dir(wm.LayoutPath(data, "mush")), 0o700); err != nil {
		t.Fatal(err)
	}
	s := newScreenEngineWith(t, true, func(o *Options) { o.Home, o.DataDir = home, data })
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "the game greets", func() bool { return s.r.has("mush|game|Welcome to the test game") })
	var got wm.WindowSpec
	var opened error
	if err := s.e.Do(func() {
		m := s.e.wmFor("mush")
		win, err := m.OpenWindow(ui.Owner("package:c/waypointmu/waypoint-mapper"), wm.WindowSpec{ID: "map", Title: "Map", Dock: "right"}, nil)
		if opened = err; err == nil {
			got = win.Spec
		}
	}); err != nil {
		t.Fatal(err)
	}
	if opened != nil {
		t.Fatal(opened)
	}
	if got.Surface != wm.Dock || got.Dock != "right" {
		t.Fatalf("a window opened with dock %q is %s on %q, want docked right", "right", got.Surface, got.Dock)
	}
}

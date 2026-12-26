// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

const dockPkg = `export function start(api) {
  const { Stack, Label } = wpmu.ui;
  wpmu.ui.wm.window({ id: "dockme", title: "Dock", surface: "dock", dock: "right", size: { w: "26%", h: "45%" } },
    Stack({ dir: "column" }, Label({ text: "hi" })));
}`

// modelPlacements is what the window's model holds for a session: the placements of its layout.
func modelPlacements(e *Engine, session string) (ps []wm.Placement, found bool) {
	_, ls := e.Model()
	for _, l := range ls {
		if l.Session == session {
			return l.Arrange.Windows, true
		}
	}
	return nil, false
}

func hasDocked(ps []wm.Placement, id string) bool {
	return slices.ContainsFunc(ps, func(p wm.Placement) bool {
		return p.Window == id && p.Surface == wm.Dock && !p.Hidden && p.Box.W > 0
	})
}

// A package window docked right appears in the layout the shell draws for a relay-attached world,
// and stays there when the window asks the world by its tab (toolbar strip, menus: they used to
// make a second, empty window manager under the tab whose console-only layout replaced the key's).
func TestAttachedPackageDockWindowReachesTheShell(t *testing.T) {
	e, r := newEngine(t)
	run := attachWorld(t, e, "cobramush")
	run.SetLink(&fakeLink{})
	installAttachedStd(t, e, r, attTab, "dev/me/dock", "js", dockPkg)
	eventually(t, r, "the window in the shell's layout", func() bool {
		ps, _ := modelPlacements(e, attTab)
		return hasDocked(ps, "dockme")
	})
	_ = e.AddonCommands(attTab) // the window asks by the tab
	_ = e.Do(func() {
		if n := len(e.sc.wms); n != 1 {
			t.Errorf("%d window managers for one attached world, want 1", n)
		}
		e.resizeWMs() // posts every manager's layout
	})
	ps, _ := modelPlacements(e, attTab)
	if !hasDocked(ps, "dockme") {
		t.Fatalf("after the window asked by the tab: %+v", ps)
	}
	// the remote inspector's rows list it by the tab, the key and the world's own name
	_ = e.Do(func() {
		for _, w := range []string{attTab, attKeyT} {
			if rows := e.windowsOf(w, ""); len(rows) != 2 {
				t.Errorf("windowsOf(%q): %+v", w, rows)
			}
		}
	})
}

// The same for a directly connected world.
func TestDirectPackageDockWindowReachesTheShell(t *testing.T) {
	e, _ := newEngine(t)
	_ = e.Do(func() {
		m := e.wmFor("mush")
		if _, err := m.OpenWindow(ui.Owner("pkg:dev/me/dock"), wm.WindowSpec{ID: "dockme", Title: "Dock", Dock: "right"}, nil); err != nil {
			t.Fatal(err)
		}
		e.postLayout("mush")
	})
	ps, found := modelPlacements(e, "mush")
	if !found || !hasDocked(ps, "dockme") {
		t.Fatalf("direct world: %+v", ps)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"path/filepath"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// saveWindowLayout and loadWindowLayout on the per-world panel profile (19 §6.3).
func TestWindowLayoutOnProfiles(t *testing.T) {
	rt, m, _, w, _ := newUILayer(t)
	m.opts.LayoutFile = filepath.Join(t.TempDir(), "window-layout.json")
	key := wm.PanelKeyFor(m.uiOwner(), userWinID("chat"))

	run(t, rt, m, `openUserWindow("chat", false, false, "left")`)
	m.SyncUI()
	if e, _, _, _, in := w.Profile("tui").Where(key); in {
		t.Fatalf("nothing is in the profile before saveWindowLayout: %s", e)
	}
	// the player docks it on the right; saveWindowLayout keeps that and records its depth
	if err := w.UserPlace("tui", userWinID("chat"), "dock", "right"); err != nil {
		t.Fatal(err)
	}
	run(t, rt, m, `assert(saveWindowLayout())`)
	prof := w.Profile("tui")
	e, _, _, fl, in := prof.Where(key)
	if !in || fl || e != "right" || prof.Edges["right"].Depth.Cells <= 0 {
		t.Fatalf("saved: in=%v float=%v edge=%q edges=%+v", in, fl, e, prof.Edges["right"])
	}
	if !prof.Panels[key].Pinned {
		t.Error("a saved place is pinned")
	}
	// loadWindowLayout brings the model in line with the profile
	run(t, rt, m, `assert(loadWindowLayout())`)
	if d := m.ws.wins["chat"].dock; d != "right" {
		t.Errorf("model dock after loadWindowLayout: %q", d)
	}
	// openUserWindow(name, false) drops the profile entry
	run(t, rt, m, `hideWindow("chat")`)
	delete(m.ws.wins, "chat")
	run(t, rt, m, `openUserWindow("chat", false, false, "top")`)
	if _, _, _, _, in := w.Profile("tui").Where(key); in {
		t.Error("restoreLayout false: the profile entry goes")
	}
}

// The legacy window-layout.json's docked windows are merged into a profile with no entry for them.
func TestLayoutFileMerge(t *testing.T) {
	_, m, _, w, _ := newUILayer(t)
	m.layout = map[string]winPlace{"chat": {Dock: "bottom", W: 300, H: 100}, "map": {X: 10, Y: 10, W: 200, H: 200}}
	other := wm.PanelKeyFor(m.uiOwner(), userWinID("map"))
	m.mergeLayoutFile(w)
	prof := w.Profile("tui")
	if e, _, _, _, in := prof.Where(wm.PanelKeyFor(m.uiOwner(), userWinID("chat"))); !in || e != "bottom" {
		t.Errorf("chat merged: %v %q", in, e)
	}
	if _, _, _, _, in := prof.Where(other); in {
		t.Error("a floating entry stays with the model's pixels")
	}
	prof.DockTo(wm.PanelKeyFor(m.uiOwner(), userWinID("chat")), "left", wm.Depth{})
	m.mergeLayoutFile(w)
	if e, _, _, _, _ := prof.Where(wm.PanelKeyFor(m.uiOwner(), userWinID("chat"))); e != "left" {
		t.Errorf("the profile's own entry wins: %q", e)
	}
}

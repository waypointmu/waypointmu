// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

type laterAsker struct {
	asks    int
	pending func(perm.Answer)
}

func (a *laterAsker) Ask(_ perm.Question, answer func(perm.Answer)) { a.asks++; a.pending = answer }

func TestFocusPermission(t *testing.T) {
	asker := &laterAsker{}
	pm := perm.NewManager(perm.Options{Asker: asker})
	settings := map[perm.CommandScope]string{}
	declared := map[string]bool{"maps": true}
	trees := ui.NewTrees(ui.Options{Commands: &cmds{}})
	w, err := New(Options{Trees: trees, Session: "s1", FocusPolicy: PermFocus(FocusHost{Perm: pm, World: "s1",
		Declared: func(id string) bool { return declared[id] },
		Setting:  func(s perm.CommandScope) string { return settings[s] }})})
	if err != nil {
		t.Fatal(err)
	}
	w.AttachHead(HeadInfo{ID: "h", Front: "gui", W: 100, H: 40})
	open := func(owner ui.Owner, id string) {
		t.Helper()
		if _, err := w.OpenWindow(owner, WindowSpec{ID: id, Surface: Dock, Dock: "right"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	open("ext:maps", "map")
	open("ext:quiet", "q")
	open(game, "g")
	focus := func() string { a, _ := w.Arrange("h"); return a.Focus }

	if err := w.Focus(game, "", "g"); !errors.Is(err, ErrNoFocus) {
		t.Fatalf("games never take the focus: %v", err)
	}
	if err := w.Focus("ext:quiet", "", "q"); !errors.Is(err, ErrNoFocus) {
		t.Fatalf("an extension without ui:focus in its manifest is refused: %v", err)
	}
	// installed scope defaults to ask: attention now, the focus once allowed
	if err := w.Focus("ext:maps", "", "map"); err != nil || asker.asks != 1 || focus() == "map" {
		t.Fatalf("ask: err=%v asks=%d focus=%q", err, asker.asks, focus())
	}
	if _, ok := w.Attention().Get(w.PanelKey(w.windows["map"])); !ok {
		t.Fatal("a pending focus request flags the panel")
	}
	asker.pending(perm.AllowAlways)
	if focus() != "map" {
		t.Fatalf("allowed: focus=%q", focus())
	}
	// remembered: no second question
	if err := w.Focus("ext:maps", "", "map"); err != nil || asker.asks != 1 {
		t.Fatalf("remembered: err=%v asks=%d", err, asker.asks)
	}
	// focus_installed=deny wins over the grant
	settings[perm.ScopeInstalled] = "deny"
	if err := w.Focus("ext:maps", "", "map"); !errors.Is(err, ErrNoFocus) {
		t.Fatalf("deny: %v", err)
	}
	// the user's own scripts: allowed by default, revocable with focus_user=deny
	if err := w.Focus(UserScripts, "", "q"); err != nil || focus() != "q" {
		t.Fatalf("user scripts: err=%v focus=%q", err, focus())
	}
	settings[perm.ScopeUser] = "deny"
	if err := w.Focus(UserScripts, "", "map"); !errors.Is(err, ErrNoFocus) {
		t.Fatalf("focus_user=deny: %v", err)
	}
	// the engine itself is not subject to the setting
	if err := w.Focus("engine", "", "map"); err != nil || focus() != "map" {
		t.Fatalf("engine: err=%v focus=%q", err, focus())
	}
}

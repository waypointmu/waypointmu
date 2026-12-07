// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import "testing"

type fixedAsker struct {
	a    Answer
	asks int
}

func (f *fixedAsker) Ask(_ Question, answer func(Answer)) { f.asks++; answer(f.a) }

func TestCommandDecision(t *testing.T) {
	ask := &fixedAsker{a: AllowAlways}
	m := NewManager(Options{Asker: ask})
	pkg := Principal{Kind: WorldPkg, ID: "gauges", World: "w", Hash: "sha256:x"}
	if d, err := ParseDecision(" Ask "); err != nil || d != Ask {
		t.Fatalf("ParseDecision: %v %v", d, err)
	}
	if ScopeUser.Default() != Allow || ScopeInstalled.Default() != Ask || ScopeWorld.Default() != Ask {
		t.Error("defaults")
	}
	if ScopeOf(Principal{Kind: User}) != ScopeUser || ScopeOf(Principal{Kind: WorldPkg, Pushed: true}) != ScopeWorld ||
		ScopeOf(Principal{Kind: Extension}) != ScopeInstalled || ScopeOf(Principal{Kind: WorldPkg}) != ScopeInstalled {
		t.Error("ScopeOf")
	}
	if ScopeWorld.Setting() != "commands_world" {
		t.Error(ScopeWorld.Setting())
	}
	if m.CommandDecision(pkg, ScopeWorld, Deny) != Deny {
		t.Error("policy deny must win")
	}
	if m.CommandDecision(pkg, ScopeWorld, Allow) != Allow {
		t.Error("policy allow must win")
	}
	var got []bool
	m.RequestCommands(pkg, ScopeWorld, Ask, "adds a toolbar button", func(ok bool) { got = append(got, ok) })
	m.RequestCommands(pkg, ScopeWorld, Ask, "again", func(ok bool) { got = append(got, ok) })
	if len(got) != 2 || !got[0] || !got[1] || ask.asks != 1 {
		t.Errorf("ask once, remember: got %v after %d asks", got, ask.asks)
	}
	if m.CommandDecision(pkg, ScopeWorld, Deny) != Deny {
		t.Error("a Deny policy wins over a remembered grant")
	}
	deny := &fixedAsker{a: DenyAnswer}
	m2 := NewManager(Options{Asker: deny})
	m2.RequestCommands(pkg, ScopeInstalled, Ask, "", func(bool) {})
	if m2.CommandDecision(pkg, ScopeInstalled, Ask) != Deny {
		t.Error("a denied package is not asked again this session")
	}
}

func TestFocusDecision(t *testing.T) {
	m := NewManager(Options{Asker: &fixedAsker{a: AllowOnce}})
	ext := Principal{Kind: Extension, ID: "maps", World: "w"}
	if ScopeUser.FocusDefault() != Allow || ScopeInstalled.FocusDefault() != Ask || ScopeWorld.FocusDefault() != Deny {
		t.Error("focus defaults")
	}
	if ScopeInstalled.FocusSetting() != "focus_installed" {
		t.Error(ScopeInstalled.FocusSetting())
	}
	if m.FocusDecision(Principal{Kind: Game, World: "w"}, Allow, true) != Deny ||
		m.FocusDecision(Principal{Kind: WorldPkg, ID: "p", World: "w", Pushed: true}, Allow, true) != Deny {
		t.Error("the game and what it delivered never take the focus")
	}
	if m.FocusDecision(ext, Allow, false) != Deny {
		t.Error("undeclared in the manifest: deny")
	}
	if m.FocusDecision(ext, Allow, true) != Allow || m.FocusDecision(Principal{Kind: User}, Allow, false) != Allow {
		t.Error("allow")
	}
	var got bool
	m.RequestFocus(ext, Ask, true, "", func(ok bool) { got = ok })
	if !got || m.FocusDecision(ext, Ask, true) != Allow {
		t.Error("an allowed-once answer holds for the session")
	}
	m.SetScriptsOff("w", true)
	if m.FocusDecision(ext, Allow, true) != Deny {
		t.Error("scripts off: deny")
	}
}

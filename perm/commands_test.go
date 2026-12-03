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
	if m.CommandDecision(pkg, ScopeWorld, Deny) != Deny || m.CommandDecision(pkg, ScopeWorld, Allow) != Allow {
		t.Error("policy allow/deny must win")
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

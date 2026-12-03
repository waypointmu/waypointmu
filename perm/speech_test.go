// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import "testing"

func TestSpeechListen(t *testing.T) {
	m := NewManager(Options{})
	user := Principal{Kind: User}
	pkg := Principal{Kind: WorldPkg, ID: "voice", World: "nexus", Hash: "sha256:1"}
	pushed := pkg
	pushed.Pushed = true
	if m.Check(user, SpeechListen) != Allow {
		t.Error("the player's own scripts need no grant")
	}
	if m.Check(pkg, SpeechListen) != Ask {
		t.Error("an installed package asks")
	}
	if m.Check(pushed, SpeechListen) != Deny {
		t.Error("a game-delivered package is denied")
	}
	if err := m.Grant(pushed, SpeechListen, true); err == nil {
		t.Error("granted speech:listen to a game-delivered package")
	}
	if err := m.Grant(pkg, SpeechListen, false); err != nil {
		t.Fatal(err)
	}
	if m.Check(pkg, SpeechListen) != Allow {
		t.Error("grant not honoured")
	}
}

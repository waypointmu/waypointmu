// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"slices"
	"strings"
	"testing"
)

// A chord bound from Lua and one from JavaScript are told to the window, run when the window
// reports the press, stay in their own world, and go when their scripts stop.
func TestScriptKeysInBothLanguages(t *testing.T) {
	s := newScreenEngine(t, false)
	g := newFakeGame(t)
	info, err := s.e.Connect(WorldSpec{ID: "kw", Name: "keys", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	w := info.ID
	eventually(t, s.r, "greeting", func() bool { return s.r.has("game|Welcome") })
	s.e.PlayerSend(w, `/lua wpmu.keys.bind("Ctrl+Numpad7", function() wpmu.echo("lua pressed") end) wpmu.keys.bind("F6", "from lua") wpmu.echo("lua ready")`)
	s.e.PlayerSend(w, `/js wpmu.keys.bind("Ctrl+Shift+F5", () => wpmu.echo("js pressed")); wpmu.keys.bind("F7", "from js"); wpmu.echo("js ready")`)
	eventually(t, s.r, "the bindings", func() bool {
		return strings.Contains(s.r.dump(), "lua ready") && strings.Contains(s.r.dump(), "js ready")
	})
	want := []string{"Ctrl+Num7", "Ctrl+Shift+F5", "F6", "F7"}
	if got := s.e.ScriptKeys(w); !slices.Equal(got, want) {
		t.Fatalf("ScriptKeys = %q, want %q", got, want)
	}
	if got := s.e.ScriptKeys(""); len(got) != 0 {
		t.Fatalf("the console has a world's keys: %q", got)
	}
	if s.e.ScriptKey("", "F6") {
		t.Fatal("a world's binding took a press outside it")
	}
	eventually(t, s.r, "the scriptkeys event", func() bool {
		for _, ev := range s.r.named("scriptkeys") {
			m := ev.(map[string]any)
			if m["session"] == w && len(m["chords"].([]any)) == len(want) {
				return true
			}
		}
		return false
	})
	for _, c := range want {
		if !s.e.ScriptKey(w, c) {
			t.Fatalf("%s was not taken", c)
		}
	}
	eventually(t, s.r, "the bound functions and commands", func() bool {
		return strings.Contains(s.r.dump(), "lua pressed") && strings.Contains(s.r.dump(), "js pressed") &&
			g.received("from lua") && g.received("from js")
	})
	s.e.PlayerSend(w, "/def -b'^[[17~' = /echo tf has it") // F6: the player's binding comes first
	eventually(t, s.r, "F6 is TinyFugue's", func() bool { return !slices.Contains(s.e.ScriptKeys(w), "F6") })
	if s.e.ScriptKey(w, "F6") {
		t.Fatal("a script binding took the player's key")
	}
	s.e.PlayerSend(w, "/scripts off")
	eventually(t, s.r, "scripts off", func() bool { return len(s.e.ScriptKeys(w)) == 0 })
	if s.e.ScriptKey(w, "F6") {
		t.Fatal("a binding outlived its script")
	}
}

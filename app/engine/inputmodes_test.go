// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/head"
)

func TestModePrefix(t *testing.T) {
	e := &Engine{inputModes: map[string]map[string]*head.InputModeSet{"w": {"p": {Package: "p", Modes: []head.InputMode{
		{ID: "say", Label: "SAY", Prefix: "say "}, {ID: "tell", Label: "TELL", Prefix: "tell {name} "}}}}}}
	for _, c := range []struct {
		m    ModeLine
		want string
	}{
		{ModeLine{Package: "p", Mode: "say", Prefix: "say "}, "say "},
		{ModeLine{Package: "p", Mode: "tell", Prefix: "tell {name} ", Name: "Bob"}, "tell Bob "},
		// shown another prefix than the package offers now, gone, or a name that is more than a name
		{ModeLine{Package: "p", Mode: "say", Prefix: "ooc "}, ""},
		{ModeLine{Package: "q", Mode: "say", Prefix: "say "}, ""},
		{ModeLine{Package: "p", Mode: "tell", Prefix: "tell {name} ", Name: "Bob;quit"}, ""},
		{ModeLine{Package: "p", Mode: "tell", Prefix: "tell {name} "}, ""},
	} {
		got, err := e.modePrefix("w", c.m)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%+v: %q %v", c.m, got, err)
		}
	}
}

// A line sent with a mode chosen reaches the game with the prefix in front; "\" sends as typed, and
// a prefix the package no longer offers sends nothing.
func TestSendInMode(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("test_game|game|Welcome to the test game.") })
	say := head.InputMode{ID: "say", Label: "SAY", Prefix: "say "}
	if err := e.Do(func() { engineInput{e: e}.SetModes(e.attKey("test_game"), "me/p", []head.InputMode{say}) }); err != nil {
		t.Fatal(err)
	}
	m := ModeLine{Package: "me/p", Mode: "say", Prefix: "say "}
	if err := e.SendInMode("test_game", "hello\n\\look\n/echo local", m, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "sent", func() bool { return g.received("say hello") && g.received("look") })
	if g.received("say look") || g.received("say /echo") || g.received("\\look") {
		t.Fatal("an escaped or command line got the prefix")
	}
	m.Prefix = "tell bob "
	if err := e.SendInMode("test_game", "secret", m, true); err == nil || g.received("secret") {
		t.Fatal("a prefix that is not offered was sent")
	}
}

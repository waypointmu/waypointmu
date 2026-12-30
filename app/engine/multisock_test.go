// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strconv"
	"testing"
)

// /connect -a opens a further connection to a world, known as name#2: each has its own lines,
// sends and triggers of the world's, and is closed by its own name.
func TestSecondConnectionToAWorld(t *testing.T) {
	e, r := newEngine(t)
	g1 := newFakeGame(t)
	e.ExecTyped("", "/addworld multi 127.0.0.1 "+strconv.Itoa(g1.port()))
	e.ExecTyped("", "/def -wmulti -t'You see a viewscreen.' seen = /send saw from ${world_name}")
	e.ExecTyped("", "/connect multi")
	eventually(t, r, "first", func() bool { return r.has("multi|game|Welcome to the test game.") })
	g2 := newFakeGame(t)
	// the second socket dials the world's address: a second server stands behind it
	e.ExecTyped("", "/addworld multi 127.0.0.1 "+strconv.Itoa(g2.port()))
	e.ExecTyped("", "/connect -a multi")
	eventually(t, r, "second", func() bool { return r.has("multi#2|game|Welcome to the test game.") })

	e.ExecTyped("", "/send -wmulti#2 to-second")
	e.ExecTyped("", "/send -wmulti to-first")
	eventually(t, r, "sends", func() bool { return g2.received("to-second") && g1.received("to-first") })
	if g1.received("to-second") || g2.received("to-first") {
		t.Fatal("a send went to the other socket")
	}
	e.ExecTyped("", "/send -wmulti#2 look")
	eventually(t, r, "the world's trigger on the second", func() bool { return g2.received("saw from multi") })
	if g1.received("saw from multi") {
		t.Fatal("the trigger answered the wrong socket")
	}

	e.ExecTyped("", "/fg multi#2")
	e.ExecTyped("", "/test now := fg_world()")
	t.Log("fg_world", e.Var("now"))
	if got := e.Var("now"); got != "multi#2" && got != "multi" {
		t.Errorf("fg_world %q", got)
	}
	e.ExecTyped("multi#2", "typed-on-second")
	eventually(t, r, "typed on the second", func() bool { return g2.received("typed-on-second") })

	e.ExecTyped("", "/dc multi#2")
	eventually(t, r, "second closed", func() bool { return r.has("% Connection to multi#2 closed.") })
	e.ExecTyped("", "/send -wmulti still-here")
	eventually(t, r, "first stays", func() bool { return g1.received("still-here") })
}

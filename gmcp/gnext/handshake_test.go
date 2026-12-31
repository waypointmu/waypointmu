// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"strings"
	"testing"
	"time"
)

// A game that was not ready to read lost the greeting: it is sent again until a welcome comes.
func TestUnansweredGreetingIsRepeated(t *testing.T) {
	r := newRig(t, Options{})
	silent := 0
	r.c.OnSilent("s1", func() { silent++ })
	run := func(d time.Duration) (sets int) {
		for end := r.clk.Now().Add(d); r.clk.Now().Before(end); r.clk.Advance(time.Second) {
			r.c.Tick()
		}
		return len(r.take("Core.Supports.Set "))
	}
	if n := run(10 * time.Second); n != 2 || silent != 0 {
		t.Fatalf("%d repeats in 10s, told %d", n, silent)
	}
	// the withdrawal goes with it, so a game that did hear welcomes anew
	if got := r.take("Core.Supports.Remove "); len(got) != 2 || got[0] != `Core.Supports.Remove ["GNext"]` {
		t.Fatal(got)
	}
	if n := run(5 * time.Minute); n != 2 || silent != 1 {
		t.Fatalf("%d more repeats, told %d", n, silent)
	}
	// the next connection of the id starts over, and a welcome ends it
	r.c.Suspend("s1")
	r.g.Drop("s1")
	r.enable("s1")
	r.take("Core.")
	if n := run(4 * time.Second); n != 1 {
		t.Fatal("after a reconnect:", n)
	}
	r.welcome(welcomeBody)
	if n := run(2 * time.Minute); n != 0 {
		t.Fatal("repeated after the welcome:", n)
	}
}

// A session another holds (a relay's, Resume) is never greeted from here; Renew, for a connection
// carried across a restart, greets and from then on repeats.
func TestResumedSessionIsGreetedOnlyByRenew(t *testing.T) {
	r := newRig(t, Options{})
	r.c.Suspend("s1")
	r.g.Drop("s1")
	r.g.Resume("s1")
	if err := r.c.Attach("s1"); err != nil {
		t.Fatal(err)
	}
	r.take("Core.")
	for range 30 {
		r.c.Tick()
		r.clk.Advance(time.Second)
	}
	if got := r.take("Core."); len(got) != 0 {
		t.Fatal("greeted a session it does not hold:", got)
	}
	if err := r.c.Renew("s1"); err != nil {
		t.Fatal(err)
	}
	if got := r.take("Core."); len(got) != 3 || !strings.HasPrefix(got[0], "Core.Hello ") || got[1] != `Core.Supports.Remove ["GNext"]` {
		t.Fatal(got)
	}
}

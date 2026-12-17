// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// A line typed in the front world's tab goes to that world even when TF's current world has moved
// to another name since it came to the front: it used to print "% Not connected." in a tab
// that was connected.
func TestTypedLineReachesFrontWorldWhenTFWorldMoved(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "front", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("front|game|Welcome to the test game.") })
	_ = e.Do(func() { e.in.SetWorld("@relay/elsewhere") })
	e.PlayerSend("front", "look")
	eventually(t, r, "look reached the game", func() bool { return g.received("look") })
	e.Exec("", "/echo done")
	if txt := strings.Join(scrollText(e, "front"), "\n"); strings.Contains(txt, "Not connected") {
		t.Fatalf("typed line refused in a connected tab:\n%s", txt)
	}
}

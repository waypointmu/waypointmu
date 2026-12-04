// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

// DebugAgents follows the runtimes: one agent per world, replaced when a world's runtime is, and
// dropped when it closes. Agents read time from the server's clock.
func TestDebugAgentsFollowRuntimes(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	srv := debug.NewServer(debug.Options{Hub: devtools.NewHub(devtools.Options{}), Now: func() time.Time { return t0 }})
	ws := NewWorlds(func(string) Host { return newFakeHost() }, Options{})
	t.Cleanup(ws.CloseAll)
	var ags DebugAgents
	t.Cleanup(ags.Close)

	ws.Get("")
	alpha := ws.Get("alpha")
	ags.Sync(srv, ws)
	a := ags.Agent("alpha")
	if a == nil || a.Runtime() != alpha || ags.Agent("") == nil {
		t.Fatal("no agent for a runtime")
	}
	if !a.now().Equal(t0) {
		t.Fatalf("agent clock %v, want the server's %v", a.now(), t0)
	}
	ags.Sync(srv, ws)
	if ags.Agent("alpha") != a {
		t.Fatal("a second Sync must keep the agent of an unchanged runtime")
	}
	ws.Close("alpha")
	alpha2 := ws.Get("alpha")
	ags.Sync(srv, ws)
	if b := ags.Agent("alpha"); b == nil || b == a || b.Runtime() != alpha2 {
		t.Fatal("a replaced runtime needs a new agent")
	}
	ws.Close("alpha")
	ags.Sync(srv, ws)
	if ags.Agent("alpha") != nil {
		t.Fatal("a closed runtime keeps its agent")
	}
	ags.Sync(srv, nil)
	if ags.Agent("") != nil {
		t.Fatal("Sync with no runtimes must drop every agent")
	}
}

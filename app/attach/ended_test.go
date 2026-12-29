// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/swp/proto"

	"github.com/waypointmu/waypointmu/app/config"
)

// A tab closed while the relay cannot forget it stays closed at the next launch, replay and all,
// until the relay no longer lists the session.
func TestClosedEndedSessionStaysClosed(t *testing.T) {
	cfg := &memConfig{}
	_, _ = cfg.SaveSquatter(config.Squatter{ID: "q", Name: "R", Host: "127.0.0.1", Port: 1, Paired: true})
	s := New(Options{Config: cfg, Secrets: newMemory(), Emit: (&window{}).emit})
	defer s.Close()
	ended := proto.SessionInfo{ID: "g1", Name: "trek", State: proto.StateEnded}
	live := proto.SessionInfo{ID: "g2", Name: "live", State: proto.StateConnected}
	open := func() *conn {
		c := newConn(s, cfg.Squatters()[0], nil, false)
		t.Cleanup(c.close)
		c.sessionState(ended)
		c.sessionState(live)
		return c
	}
	c := open()
	c.dismiss("g1")
	c.dismiss("g2") // a live one only leaves this window
	if got := cfg.Squatters()[0].Dismissed; !slices.Equal(got, []string{"g1"}) {
		t.Fatalf("remembered %v", got)
	}
	c = open()
	if in := c.sessionInfos(); len(in) != 1 || in[0].Name != "live" {
		t.Fatalf("after relaunch: %+v", in)
	}
	c.linkState(remote.Info{State: remote.StateAttached, Sessions: []proto.SessionInfo{live}})
	if got := cfg.Squatters()[0].Dismissed; len(got) != 0 {
		t.Fatalf("not pruned: %v", got)
	}
}

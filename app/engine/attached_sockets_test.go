// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// A world a relay holds is a socket: listed after the direct ones as "<world>@<relay>", with its
// real host and port, open while its session is, dead once it ended.
func TestSocketFactsListsRelayHeldWorlds(t *testing.T) {
	e, _ := newEngine(t)
	r := e.AttachedRunner("home", func(rid string) string { return "@home/" + rid })
	_ = e.Do(func() {
		r.Session("trek.example:4201 @home", proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, TLS: true, State: proto.StateConnected, Unread: 3})
		r.Session("old.example:23 @home", proto.SessionInfo{ID: "s2", Name: "old", Host: "old.example", Port: 23, State: proto.StateEnded})
	})
	var got []string
	var facts = e.SocketFacts
	_ = e.Do(func() {
		for _, f := range facts() {
			got = append(got, f.World+"|"+f.Host+"|"+f.Port+"|"+f.Relay)
			switch f.World {
			case "trek@home":
				if f.State != gtfparser.SockConnected || !f.SSL || f.Unseen != 3 {
					t.Errorf("trek facts %+v", f)
				}
			case "old@home":
				if f.State != gtfparser.SockDead {
					t.Errorf("old facts %+v", f)
				}
			}
		}
	})
	want := []string{"trek@home|trek.example|4201|home", "old@home|old.example|23|home"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("facts = %v want %v", got, want)
	}
}

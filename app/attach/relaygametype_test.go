// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"testing"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// A relayed world has the game type its relay detected, so the MU* tools work without the world record
// naming one; the record's own setting still wins.
func TestRelayGameType(t *testing.T) {
	detected := proto.SessionInfo{GameType: "cobramush", GameTypeSource: "banner"}
	g := relayGameType("", "", detected)
	if g.Type != "cobramush" || g.Family != "mush" || g.Source != "banner" || g.Name == "" {
		t.Fatalf("the relay's detected type was not used: %+v", g)
	}
	if g := relayGameType("pennmush", "", detected); g.Type != "pennmush" {
		t.Fatalf("the record's override lost to the relay: %+v", g)
	}
	if g := relayGameType("", "", proto.SessionInfo{}); g.Type != "" || g.Family != "" {
		t.Fatalf("nothing known, but a type was made up: %+v", g)
	}
	if g := relayGameType("", "", proto.SessionInfo{GameType: "diku"}); g.Source != "relay" || g.Family != "diku" {
		t.Fatalf("a missing source, or a non-MU* family: %+v", g)
	}
}

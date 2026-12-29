// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// A replayed line is shown, gagged and highlighted as any line, and nothing acts on it: no trigger
// body, no send. What the game says after the replay is acted on.
func TestReplayedDataDoesNotAct(t *testing.T) {
	s := newScreenEngine(t, false)
	conn, heard := heardGame(t, s, "rp")
	eventually(t, s.r, "greeted", func() bool { return s.r.has("hello from the game") })
	for _, c := range []string{
		"/def -mglob -t'* waves' wave=waved back",
		"/def -ag -mglob -t'noise *'",
	} {
		s.e.Head().SendLine("rp", c)
	}
	mark := func(m gnet.Mark) {
		_ = s.e.Do(func() { s.e.onNet(s.e.order[0], m) })
	}
	data := func(txt string) {
		_ = s.e.Do(func() {
			x := s.e.order[0]
			s.e.onNet(x, telnet.Text{Data: []byte(txt)})
		})
	}
	mark(gnet.Mark{Replay: true})
	data("noise one\r\nAnn waves\r\n")
	mark(gnet.Mark{})
	eventually(t, s.r, "the replayed line", func() bool { return s.r.has("Ann waves") })
	conn.Write([]byte("Bob waves\r\n"))
	eventually(t, s.r, "the live one answered", func() bool { return heard() != "" && strings.Contains(heard(), "waved back") })
	if n := strings.Count(heard(), "waved back"); n != 1 {
		t.Fatalf("the trigger sent %d times: %q", n, heard())
	}
	if s.r.has("noise one") {
		t.Fatal("a gag does not apply to a replayed line")
	}
}

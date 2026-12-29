// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// The relayCompression setting decides whether the desktop offers zlink; a relay that announces it
// then compresses, and the text arrives whole either way.
func TestRelayCompressionSetting(t *testing.T) {
	long := strings.Repeat("The shuttle to deck 4 departs in 12 minutes. ", 20)
	for _, on := range []bool{false, true} {
		r := newRigWith(t, func(c *wire.ServerConfig) { c.Zlink = true })
		r.e.addSession("live")
		r.e.line("live", long, proto.KindGame)
		cfg := &memConfig{}
		cfg.set.RelayCompression = on
		w := &window{}
		s := newService(t, cfg, w)
		_, err := s.Pair(r.host, r.port, "home", r.code(t), "")
		if err != nil {
			t.Fatal(err)
		}
		sq := cfg.Squatters()[0]
		id := Join(sq.ID, "live")
		eventually(t, "the text", func() bool { return strings.Contains(w.text(id), long) })
		c := s.conn(sq.ID)
		if got := c.link.Compressed(); got != on {
			t.Fatalf("setting %v: link compressed %v", on, got)
		}
	}
}

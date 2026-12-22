// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"testing"

	"github.com/waypointmu/waypointmu/swp/wire"
)

// A link offers zlink only when asked to, and a holder agrees only when it announces it: every
// other combination connects as before, uncompressed.
func TestLinkZlinkNegotiation(t *testing.T) {
	for _, c := range []struct{ server, client, want bool }{
		{true, true, true}, {true, false, false}, {false, true, false}, {false, false, false}} {
		r := newRig(t, false, func(sc *wire.ServerConfig) { sc.Zlink = c.server })
		l := r.link(t, &recorder{}, wire.RoleAdmin, func(lc *LinkConfig) { lc.Zlink = c.client })
		if err := l.Connect(ctx5(t)); err != nil {
			t.Fatal(err)
		}
		if l.Compressed() != c.want {
			t.Fatalf("server %v client %v: compressed %v", c.server, c.client, l.Compressed())
		}
	}
}

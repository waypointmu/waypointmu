// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"
	"time"
)

// A line typed in a direct session's tab goes out on that session's own connection, never to a
// relay-held session of the same game (same host and port), whichever was created first and
// whichever is in front.
func TestTypedLineStaysInItsTab(t *testing.T) {
	for _, relayFirst := range []bool{false, true} {
		for _, fgDirect := range []bool{true, false} {
			g := newMultiGame(t, "hi\r\n")
			e, r := newEngine(t)
			link := &attLink{}
			attach := func() {
				wvAttach(t, e, "sq", "s1", "TyphonRelay", "127.0.0.1", g.port(), link)
			}
			if relayFirst {
				attach()
			}
			if _, err := e.Connect(WorldSpec{ID: "w1", Name: "TyphonAccords", Host: "127.0.0.1", Port: g.port()}); err != nil {
				t.Fatal(err)
			}
			eventually(t, r, "connected", func() bool { return r.has("% Connected") })
			if !relayFirst {
				attach()
			}
			if !fgDirect {
				_ = e.Do(func() { e.foreground(nil, true) })
			}
			e.PlayerSend("TyphonAccords", "xyztest0")
			eventually(t, r, "sent on the direct connection", func() bool { return g.has("1:xyztest0") })
			time.Sleep(100 * time.Millisecond)
			link.mu.Lock()
			n := len(link.sent)
			link.mu.Unlock()
			if n != 0 {
				t.Errorf("relayFirst=%v fgDirect=%v: the typed line went to the relay session: %v", relayFirst, fgDirect, link.sent)
			}
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import "testing"

func TestLoopback(t *testing.T) {
	for _, h := range []string{"localhost", "LocalHost.", "game.localhost", "127.0.0.1", "127.9.8.7", "::1", "[::1]"} {
		if !Loopback(h) {
			t.Errorf("%q is this computer", h)
		}
	}
	for _, h := range []string{"", "localhost.example.org", "10.0.0.1", "192.168.1.2", "relay.example.org", "::2"} {
		if Loopback(h) {
			t.Errorf("%q is not this computer", h)
		}
	}
}

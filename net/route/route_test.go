// SPDX-License-Identifier: GPL-3.0-or-later

package route

import "testing"

func kinds(list []Endpoint) (out string) {
	for _, p := range list {
		out += p.Kind + " "
	}
	return out
}

func TestRouteOrderAndSafety(t *testing.T) {
	all := []Endpoint{{Kind: KindPlain}, {Kind: KindWS}, {Kind: KindWSS}, {Kind: KindTLS, Port: 2}}
	for _, c := range []struct {
		name     string
		r        Route
		password bool
		want     string
		held     int
	}{
		{"order", Route{Endpoints: all}, false, "tls wss plain ws ", 0},
		{"last first in its class", Route{Endpoints: all, Last: KindWS}, false, "tls wss ws plain ", 0},
		{"encrypted before", Route{Endpoints: all, Secure: true}, false, "tls wss ", 2},
		{"password", Route{Endpoints: all}, true, "tls wss ", 2},
		{"password, plain only", Route{Endpoints: all[:1]}, true, "plain ", 0},
		{"chosen", Route{Endpoints: all, Secure: true, Choice: KindPlain}, true, "plain ", 0},
		{"guessed TLS holds nothing", Route{Endpoints: []Endpoint{{Kind: KindTLS, Guess: true}, {Kind: KindPlain}}}, true, "tls plain ", 0},
	} {
		got, held := Candidates(c.r, "h", 1, c.password)
		if kinds(got) != c.want || held != c.held {
			t.Errorf("%s: %q held %d, want %q %d", c.name, kinds(got), held, c.want, c.held)
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package wire

import (
	"testing"

	"github.com/waypointmu/waypointmu/head/control"
)

// hello.client and hello.label reach the peer the holder sees, cleaned, and a client that sends
// neither (or an application that is not a WaypointMU client) is the zero Client.
func TestHelloLabelReachesThePeer(t *testing.T) {
	r := newRig(t, nil)
	cases := []struct {
		name, label string
		want        control.Client
	}{
		{"WaypointMU Client", "  Home\nMac ", control.Client{Kind: "desktop", Name: "Home Mac"}},
		{"wpmu", "", control.Client{Kind: "terminal"}},
		{"WaypointMU Web", "Work", control.Client{Kind: "web", Name: "Work"}},
		{"some other app", "", control.Client{}},
	}
	for _, c := range cases {
		cl, err := r.dial(ClientOptions{ClientName: c.name, Label: c.label})
		if err != nil {
			t.Fatal(err)
		}
		r.fb.mu.Lock()
		p := r.fb.peers[len(r.fb.peers)-1]
		r.fb.mu.Unlock()
		if got := ClientOf(p); got != c.want {
			t.Errorf("%q/%q: %+v", c.name, c.label, got)
		}
		cl.Close()
	}
}

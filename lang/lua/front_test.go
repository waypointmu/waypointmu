// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "testing"

func echoed(h *fakeHost, want string) bool {
	for _, sp := range h.echoes {
		s := ""
		for _, x := range sp {
			s += x.S
		}
		if s == want {
			return true
		}
	}
	return false
}

// wpmu.front is the front end (Options.Front), nil when the host sets none.
func TestFront(t *testing.T) {
	r, h := newRT(t, Options{Front: "gui"})
	mustLoad(t, r, `wpmu.echo("front=" .. tostring(wpmu.front), "w")`)
	if !echoed(h, "front=gui") {
		t.Fatalf("echoes %v", h.echoes)
	}
	r2, h2 := newRT(t, Options{})
	mustLoad(t, r2, `wpmu.echo("front=" .. tostring(wpmu.front), "w")`)
	if !echoed(h2, "front=nil") {
		t.Fatalf("echoes %v", h2.echoes)
	}
}

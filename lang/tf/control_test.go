// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"testing"

	"github.com/waypointmu/waypointmu/head/control"
)

// ctlFake is a Client that shares sessions: Trek is controlled by the relay, Home by this client.
type ctlFake struct{ *fake }

func (ctlFake) ControlOf(world string) (control.Info, bool) {
	switch world {
	case "Trek":
		return control.Info{Controller: "Relay1", Mine: false, Kind: control.ActorRelay}, true
	case "Home":
		return control.Info{Controller: "me", Mine: true}, true
	}
	return control.Info{}, false
}

func TestHostControllerAnswers(t *testing.T) {
	h := newHost(t, &fake{})
	// a client that shares nothing controls everything
	if id, mine, ok := h.Controller("x"); id != "" || !mine || !ok {
		t.Fatalf("no source: %q %v %v", id, mine, ok)
	}
	h2 := NewHost(ctlFake{&fake{}})
	if id, mine, ok := h2.Controller("Trek"); id != "Relay1" || mine || !ok {
		t.Fatalf("Trek: %q %v %v", id, mine, ok)
	}
	if id, mine, ok := h2.Controller("Home"); id != "me" || !mine || !ok {
		t.Fatalf("Home: %q %v %v", id, mine, ok)
	}
	if _, _, ok := h2.Controller("Nowhere"); ok {
		t.Fatal("unknown world")
	}
}

// With the dependency's gtfparser (v0.1.1) the CONTROL hook does not exist: the host says so and
// fires nothing. When the dependency carries it, this test still holds (the hook is enabled and
// ControlChanged reports it fired).
func TestHostControlHookIsGatedOnTheInterpreter(t *testing.T) {
	h := newHost(t, &fake{})
	if h.ControlChanged("Relay1", "me", "dropped") {
		t.Fatal("fired before it was enabled")
	}
	if on := h.EnableControlHook(); on != h.ControlChanged("Relay1", "me", "dropped") {
		t.Fatalf("enabled %v but fired differently", on)
	}
}

func TestControlHookArgs(t *testing.T) {
	l := control.Labels{Relay: "Relay1"}
	kinds := func(id string) control.Actor {
		if id == "9" {
			return control.ActorAdmin
		}
		return control.ActorClient
	}
	// this client's seat: the relay assumed, the client was "me"
	c := control.Change{Session: "s", Controller: "", Previous: "1", Reason: control.ReasonLeaseEnded}
	if a, b, r := control.HookArgs(c, "1", l, kinds); a != "Relay1" || b != "me" || r != "dropped" {
		t.Fatalf("%q %q %q", a, b, r)
	}
	// the admin takes control from this client
	c = control.Change{Session: "s", Controller: "9", Previous: "1", Reason: control.ReasonAdminControl}
	if a, b, r := control.HookArgs(c, "1", l, kinds); a != "admin" || b != "me" || r != "takeover" {
		t.Fatalf("%q %q %q", a, b, r)
	}
	// the relay's own seat (self ""): the holder is "me"
	c = control.Change{Session: "s", Controller: "", Previous: "9", Reason: control.ReasonRelease}
	if a, b, r := control.HookArgs(c, "", l, kinds); a != "me" || b != "admin" || r != "release" {
		t.Fatalf("%q %q %q", a, b, r)
	}
}

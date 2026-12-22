// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"errors"
	"strings"
	"testing"

	"github.com/waypointmu/gtfparser"
)

type relays struct {
	names       []string
	def, last   string
	opened      []string
	worlds      []RelayWorld
	failOpening error
}

func (r *relays) Names() []string { return r.names }
func (r *relays) Default() string { return r.def }
func (r *relays) Last() string    { return r.last }
func (r *relays) Open(relay string, w RelayWorld) error {
	if r.failOpening != nil {
		return r.failOpening
	}
	r.opened = append(r.opened, relay)
	r.worlds = append(r.worlds, w)
	return nil
}

func relayHost(t *testing.T, r *relays) (*Host, *fake) {
	t.Helper()
	f := &fake{}
	h := newHost(t, f)
	WrapConnect(h.in, r)
	return h, f
}

func TestConnectRelayOptions(t *testing.T) {
	for _, c := range []struct {
		name, line   string
		r            relays
		relay        string // "" = opened here
		world        RelayWorld
		local, fails string
	}{
		{name: "plain stays here", line: "/connect mud.example 23", r: relays{names: []string{"Nexus"}},
			local: "connect (unnamed1) mud.example 23"},
		{name: "-r names a paired relay", line: "/connect -r Nexus mud.example 23", r: relays{names: []string{"Nexus", "Attic"}},
			relay: "Nexus", world: RelayWorld{Host: "mud.example", Port: 23}},
		{name: "a relay name is case-insensitive", line: "/connect -r nexus mud.example 23", r: relays{names: []string{"Nexus"}},
			relay: "Nexus", world: RelayWorld{Host: "mud.example", Port: 23}},
		{name: "a default relay never takes localhost", line: "/connect localhost 4211",
			r: relays{names: []string{"Nexus"}, def: "Nexus"}, local: "connect (unnamed1) localhost 4211"},
		{name: "nor 127.0.0.1", line: "/connect 127.0.0.1 4211",
			r: relays{names: []string{"Nexus"}, def: "Nexus"}, local: "connect (unnamed1) 127.0.0.1 4211"},
		{name: "a named relay still gets its own localhost", line: "/connect -r Nexus localhost 4211",
			r: relays{names: []string{"Nexus"}, def: "Nexus"}, relay: "Nexus", world: RelayWorld{Host: "localhost", Port: 4211}},
		{name: "-r without a relay name: the last relay used", line: "/connect -r mud.example 23",
			r: relays{names: []string{"Nexus", "Attic"}, last: "Attic", def: "Nexus"}, relay: "Attic", world: RelayWorld{Host: "mud.example", Port: 23}},
		{name: "then the default relay", line: "/connect -r mud.example 23",
			r: relays{names: []string{"Nexus", "Attic"}, def: "Nexus"}, relay: "Nexus", world: RelayWorld{Host: "mud.example", Port: 23}},
		{name: "then the only relay", line: "/connect -r mud.example 23",
			r: relays{names: []string{"Attic"}}, relay: "Attic", world: RelayWorld{Host: "mud.example", Port: 23}},
		{name: "several and none chosen", line: "/connect -r mud.example 23",
			r: relays{names: []string{"Nexus", "Attic"}}, fails: "which relay"},
		{name: "none paired", line: "/connect -r mud.example 23", r: relays{}, fails: "no relay is paired"},
		{name: "a relay wins over a host of its name", line: "/connect -r Nexus 23",
			r: relays{names: []string{"Nexus"}}, relay: "Nexus", world: RelayWorld{Ref: "23"}},
		{name: "-r -- makes it a host", line: "/connect -r -- Nexus 23",
			r: relays{names: []string{"Nexus"}}, relay: "Nexus", world: RelayWorld{Host: "Nexus", Port: 23}},
		{name: "a quoted word is a host", line: `/connect -r "Nexus" 23`,
			r: relays{names: []string{"Nexus"}}, relay: "Nexus", world: RelayWorld{Host: "Nexus", Port: 23}},
		{name: "-rName is the relay", line: "/connect -rAttic mud.example 23",
			r: relays{names: []string{"Nexus", "Attic"}}, relay: "Attic", world: RelayWorld{Host: "mud.example", Port: 23}},
		{name: "-rName must be paired", line: "/connect -rGone mud.example 23",
			r: relays{names: []string{"Nexus"}}, fails: "no relay named Gone"},
		{name: "a world the relay defines", line: "/connect -r Nexus Hub",
			r: relays{names: []string{"Nexus"}}, relay: "Nexus", world: RelayWorld{Ref: "Hub"}},
		{name: "TinyFugue's options travel", line: "/connect -bx -r Nexus mud.example 23",
			r: relays{names: []string{"Nexus"}}, relay: "Nexus", world: RelayWorld{Host: "mud.example", Port: 23, TLS: true, Bg: true}},
		{name: "the default relay takes a plain /connect", line: "/connect mud.example 23",
			r: relays{names: []string{"Nexus"}, def: "Nexus"}, relay: "Nexus", world: RelayWorld{Host: "mud.example", Port: 23}},
		{name: "-L overrides the default", line: "/connect -L mud.example 23",
			r: relays{names: []string{"Nexus"}, def: "Nexus"}, local: "connect (unnamed1) mud.example 23"},
		{name: "-r and -L", line: "/connect -r -L mud.example 23", r: relays{names: []string{"Nexus"}}, fails: "contradict"},
		{name: "a bad port", line: "/connect -r Nexus mud.example x", r: relays{names: []string{"Nexus"}}, fails: "not a port"},
		{name: "the relay refuses at once", line: "/connect -r Nexus mud.example 23",
			r: relays{names: []string{"Nexus"}, failOpening: errors.New("not connected")}, fails: "Nexus: not connected"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := c.r
			h, f := relayHost(t, &r)
			h.in.Exec(c.line)
			switch {
			case c.fails != "":
				if len(r.opened) != 0 || len(connects(f)) != 0 || !strings.Contains(strings.Join(f.calls, "\n"), c.fails) {
					t.Fatalf("want %q; opened %v, calls %q", c.fails, r.opened, f.calls)
				}
			case c.relay == "":
				if got := connects(f); len(r.opened) != 0 || len(got) != 1 || got[0] != c.local {
					t.Fatalf("local: %q, opened on %v", got, r.opened)
				}
			default:
				if len(r.opened) != 1 || r.opened[0] != c.relay || r.worlds[0] != c.world || len(connects(f)) != 0 {
					t.Fatalf("opened %v %+v, want %s %+v (calls %q)", r.opened, r.worlds, c.relay, c.world, f.calls)
				}
			}
		})
	}
}

func TestConnectRelaySendsAWorldDefinedHere(t *testing.T) {
	r := &relays{names: []string{"Nexus"}}
	h, _ := relayHost(t, r)
	h.in.DefineWorld(gtfparser.WorldInfo{Name: "Cave", Host: "cave.example.org", Port: "4201", SSL: true})
	h.in.Exec("/connect -r Cave")
	if len(r.worlds) != 1 || r.worlds[0] != (RelayWorld{Name: "Cave", Host: "cave.example.org", Port: 4201, TLS: true}) {
		t.Fatalf("%+v", r.worlds)
	}
}

func TestConnectWithoutRelayOptionsIsTinyFugues(t *testing.T) {
	r := &relays{names: []string{"Nexus"}}
	h, f := relayHost(t, r)
	h.in.Exec("/connect -z mud 1")
	if len(r.opened) != 0 || len(connects(f)) != 0 || !strings.Contains(strings.Join(f.calls, "\n"), "invalid option") {
		t.Fatalf("calls %q", f.calls)
	}
}

// routedRelays also knows which saved worlds run on a relay (WorldRoutes).
type routedRelays struct {
	relays
	routes map[string][2]string
}

func (r *routedRelays) RouteOf(w string) (string, string, bool) {
	v, ok := r.routes[w]
	return v[0], v[1], ok
}

func TestConnectUsesTheWorldsOwnRelay(t *testing.T) {
	define := func(h *Host) {
		h.in.DefineWorld(gtfparser.WorldInfo{Name: "trek", Host: "trek.example", Port: "4000"})
		h.in.DefineWorld(gtfparser.WorldInfo{Name: "plain", Host: "plain.example", Port: "4001"})
		h.in.DefineWorld(gtfparser.WorldInfo{Name: "loop", Host: "127.0.0.1", Port: "4002"})
	}
	mk := func(def string) *routedRelays {
		return &routedRelays{relays: relays{names: []string{"Nexus", "Attic"}, def: def},
			routes: map[string][2]string{"trek": {"Nexus", ""}, "hub": {"Attic", "Hub"}, "loop": {"Attic", ""}, "gone": {"Old", ""}}}
	}
	run := func(r *routedRelays, line string) *fake {
		f := &fake{}
		h := newHost(t, f)
		WrapConnect(h.in, r)
		define(h)
		h.in.Exec(line)
		return f
	}
	t.Run("a routed world opens on its relay, default here", func(t *testing.T) {
		r := mk("")
		f := run(r, "/connect trek")
		if len(r.opened) != 1 || r.opened[0] != "Nexus" || r.worlds[0] != (RelayWorld{Name: "trek", Host: "trek.example", Port: 4000}) || len(connects(f)) != 0 {
			t.Fatalf("%v %+v %q", r.opened, r.worlds, f.calls)
		}
	})
	t.Run("it beats a different default relay, and options travel", func(t *testing.T) {
		r := mk("Attic")
		run(r, "/connect -bx trek")
		if len(r.opened) != 1 || r.opened[0] != "Nexus" || !r.worlds[0].Bg || !r.worlds[0].TLS {
			t.Fatalf("%v %+v", r.opened, r.worlds)
		}
	})
	t.Run("the relay's own world is the Ref", func(t *testing.T) {
		r := mk("")
		run(r, "/connect -l hub")
		if len(r.opened) != 1 || r.opened[0] != "Attic" || r.worlds[0] != (RelayWorld{Name: "hub", Ref: "Hub", NoLogin: true}) {
			t.Fatalf("%v %+v", r.opened, r.worlds)
		}
	})
	t.Run("-L forces this computer", func(t *testing.T) {
		r := mk("")
		f := run(r, "/connect -L trek")
		if len(r.opened) != 0 || len(connects(f)) != 1 {
			t.Fatalf("%v %q", r.opened, f.calls)
		}
	})
	t.Run("-r overrides the world's relay", func(t *testing.T) {
		r := mk("")
		run(r, "/connect -r Attic trek")
		if len(r.opened) != 1 || r.opened[0] != "Attic" {
			t.Fatalf("%v", r.opened)
		}
	})
	t.Run("an unpaired relay warns and opens nothing", func(t *testing.T) {
		r := mk("")
		f := run(r, "/connect gone")
		if len(r.opened) != 0 || len(connects(f)) != 0 || !strings.Contains(strings.Join(f.calls, "\n"), "relay Old, which is not paired") {
			t.Fatalf("%v %q", r.opened, f.calls)
		}
	})
	t.Run("a plain world follows the old rule", func(t *testing.T) {
		r := mk("")
		f := run(r, "/connect plain")
		if len(r.opened) != 0 || len(connects(f)) != 1 {
			t.Fatalf("%v %q", r.opened, f.calls)
		}
		r = mk("Nexus")
		run(r, "/connect plain")
		if len(r.opened) != 1 || r.opened[0] != "Nexus" {
			t.Fatalf("default: %v", r.opened)
		}
	})
	t.Run("a routed world keeps its relay on a loopback host", func(t *testing.T) {
		r := mk("")
		run(r, "/connect loop")
		if len(r.opened) != 1 || r.opened[0] != "Attic" {
			t.Fatalf("%v", r.opened)
		}
	})
}

// An implementer without RouteOf is exactly as before.
func TestConnectWithoutRouteOfIsUnchanged(t *testing.T) {
	r := &relays{names: []string{"Nexus"}}
	h, f := relayHost(t, r)
	h.in.DefineWorld(gtfparser.WorldInfo{Name: "trek", Host: "trek.example", Port: "4000"})
	h.in.Exec("/connect trek")
	if len(r.opened) != 0 || len(connects(f)) != 1 {
		t.Fatalf("%v %q", r.opened, f.calls)
	}
}

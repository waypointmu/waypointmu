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

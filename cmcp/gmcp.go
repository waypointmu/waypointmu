// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"sort"
	"strings"

	sdk "github.com/waypointmu/cmcp/sdks/go/session"
	"github.com/waypointmu/waypointmu/gmcp"
)

// GateOwner holds the CMCP gate in Core.Supports.
const GateOwner = "cmcp"

// Attach connects a session's core to the engine's GMCP layer: it holds the gate ("Cobra 2" in
// Core.Supports.Set, so attach before the layer enables GMCP), claims the Cobra and Sound namespaces
// and, once the game has welcomed it, every data package the definition declares or a subscription
// names, as they appear, and feeds
// the claimed messages to the core one by one. Send should be left nil in Options when the layer
// sends (Attach sets it). The returned func releases the claims and the gate.
func Attach(g *gmcp.State, world string, s *Session) (detach func()) {
	if s.o.Send == nil {
		s.o.Send = func(pkg string, payload any) error { return g.Send(world, pkg, payload) }
	}
	_ = g.AddSupportsAs(world, GateOwner, gmcp.CobraGate)
	a := &attachment{g: g, world: world, s: s, claimed: map[string]func(){}}
	a.claim("Cobra")
	a.claim("Sound")
	stop := s.Listen(func(e Event) {
		if e.Kind == Changed || e.Kind == Data {
			a.follow()
		}
	})
	a.follow()
	return func() {
		stop()
		names := make([]string, 0, len(a.claimed))
		for n := range a.claimed {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			a.claimed[n]()
		}
		a.claimed = map[string]func(){}
		_ = g.RemoveSupportsAs(world, GateOwner, gmcp.CobraGate)
	}
}

type attachment struct {
	g       *gmcp.State
	world   string
	s       *Session
	claimed map[string]func()
}

func (a *attachment) claim(prefix string) {
	for p := range a.claimed {
		if gmcp.Covers(p, prefix) {
			return
		}
	}
	rel, err := a.g.ClaimSession(a.world, prefix, func(m gmcp.Message) { a.s.Feed(m.Package, m.Data) })
	if err != nil {
		a.s.debugf("cannot receive %s: %v", prefix, err)
		return
	}
	a.claimed[prefix] = rel
}

// follow claims the data packages the definition declares and the subscriptions name. A package
// under another one listed (Space.Power.Group under Space.Power) comes with that one's claim.
//
// Nothing is claimed until the game has welcomed this client: the SDK takes no data before that,
// yet already lists Space.Ship.Status, and claiming it keeps a game that does not speak CMCP (a
// GMCP+ one) from having it.
func (a *attachment) follow() {
	u := a.s.UI()
	if u.State != sdk.StateReady {
		return
	}
	var pkgs []string
	if d := u.Definition; d != nil {
		for p := range d.Packages {
			pkgs = append(pkgs, p)
		}
	}
	for _, sub := range u.Subs {
		pkgs = append(pkgs, sub.Pkg)
	}
	sort.Strings(pkgs) // parents first
	for _, p := range pkgs {
		under := false
		for _, q := range pkgs {
			if q != p && strings.HasPrefix(p, q+".") {
				under = true
			}
		}
		if !under {
			a.claim(p)
		}
	}
}

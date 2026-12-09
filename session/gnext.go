// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"fmt"
	"slices"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// GNext is the GNext client of a Manager: a *gnext.Client that also records what the client asks
// for, per world. A connection drop ends the session and with it its GNext state, but the wanted
// set outlives it: the next session of the world restores it after its Welcome (SPEC.2 section
// 2.3.1 rule 3: a new session starts with an empty set, and the client asks again). Packages of other
// specifications are asked for with Core.Supports, and are wanted and restored the same way
// (ADR 0009). The server's refusals (ok:false in
// GNext.Subscribed) remove a package from the set, so it is never restored.
type GNext struct {
	*gnext.Client
	m *Manager
}

// Subscribe is gnext.Client.Subscribe; the requests it accepts are wanted for the session's world.
func (g *GNext) Subscribe(session string, reqs ...gnext.SubReq) error {
	if err := g.Client.Subscribe(session, reqs...); err != nil {
		return err
	}
	if s, ok := g.m.byID[ID(session)]; ok {
		g.m.recordWanted(s.world, reqs)
	}
	return nil
}

// Unsubscribe is gnext.Client.Unsubscribe; the packages are no longer wanted for the session's world.
func (g *GNext) Unsubscribe(session string, pkgs ...string) error {
	if err := g.Client.Unsubscribe(session, pkgs...); err != nil {
		return err
	}
	if s, ok := g.m.byID[ID(session)]; ok {
		for _, p := range pkgs {
			g.m.dropWanted(s.world, p)
		}
	}
	return nil
}

// recordWanted adds reqs to the wanted set of world; a request for a package already wanted
// replaces it (a new rate or args).
func (m *Manager) recordWanted(world string, reqs []gnext.SubReq) {
	if len(reqs) == 0 {
		return
	}
	set := m.wanted[world]
	if set == nil {
		set = map[string]gnext.SubReq{}
		m.wanted[world] = set
	}
	for _, r := range reqs {
		set[r.Pkg] = r
	}
}

// dropWanted removes one package from the wanted set of world.
func (m *Manager) dropWanted(world, pkg string) {
	if set := m.wanted[world]; set != nil {
		delete(set, pkg)
		if len(set) == 0 {
			delete(m.wanted, world)
		}
	}
}

// wantedFor returns the wanted set of world, sorted by package name.
func (m *Manager) wantedFor(world string) []gnext.SubReq {
	set := m.wanted[world]
	pkgs := make([]string, 0, len(set))
	for p := range set {
		pkgs = append(pkgs, p)
	}
	slices.Sort(pkgs)
	out := make([]gnext.SubReq, 0, len(pkgs))
	for _, p := range pkgs {
		out = append(out, set[p])
	}
	return out
}

// forgetRefused drops the packages the server refused from the wanted set of world. It is the
// GNext.Subscribed listener of every session.
func (m *Manager) forgetRefused(world string, subs []gnext.SubEntry) {
	for _, e := range subs {
		if e.Rejected() {
			m.dropWanted(world, e.Pkg)
		}
	}
}

// restoreGNext runs after every GMCP message. On the first GNext Welcome of a session it sends the
// wanted set of the session's world again: a new session starts with no subscriptions. A later
// welcome on the same session (GMCP turned off and on) is left to gnext, which keeps its own
// wanted set across Reset.
func (s *Session) restoreGNext() {
	gn := s.m.gnext
	if gn == nil || s.welcomed {
		return
	}
	if _, ok := gn.Welcome(string(s.id)); !ok {
		return
	}
	s.welcomed = true
	reqs := s.m.wantedFor(s.world)
	if len(reqs) == 0 {
		return
	}
	if err := gn.Client.Subscribe(string(s.id), reqs...); err != nil && s.m.o.GNext.OnError != nil {
		s.m.o.GNext.OnError(string(s.id), fmt.Errorf("restoring subscriptions of %s: %w", s.world, err))
	}
}

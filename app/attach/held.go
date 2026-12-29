// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"strings"

	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// held.go: looking at what a relay already holds, so a new connection is made only when no live
// one of the world exists there (auto-reconnect, start-up autoconnect, Connect on a world routed
// through a relay), and what a relay tab was opened as (Save as world, rename).

// sameWorld says whether a relay's session is the world w: the same address, and the same name
// (a session or world without a name of its own, or an "(unnamed1)" one, matches any).
func sameWorld(s proto.SessionInfo, w proto.World) bool {
	if !strings.EqualFold(strings.TrimSpace(s.Host), strings.TrimSpace(w.Host)) || s.Port != w.Port {
		return false
	}
	if s.Name == "" || w.Name == "" || unnamed.MatchString(s.Name) || unnamed.MatchString(w.Name) {
		return true
	}
	return strings.EqualFold(s.Name, w.Name)
}

// FindHeld is the live session the relay already holds of the world w (same address and name),
// brought back to the window if it had been closed there. skip is a session id (the window's) not to
// answer, the ended one a reconnect is for.
func (s *Service) FindHeld(relay string, w proto.World, skip string) (engine.SessionInfo, bool) {
	c := s.conn(relay)
	if c == nil || w.Host == "" {
		return engine.SessionInfo{}, false
	}
	c.mu.Lock()
	for _, rid := range c.order {
		r := c.sess[rid]
		if r == nil || c.pre.id(rid) == skip || r.info.State == proto.StateEnded || !sameWorld(r.info, w) {
			continue
		}
		r.gone = false
		in := c.infoLocked(rid, r)
		c.mu.Unlock()
		c.emitSession(rid)
		return in, true
	}
	c.mu.Unlock()
	return engine.SessionInfo{}, false
}

// SessionLive is the window's session id when it is a session this service knows that is not ended.
func (s *Service) SessionLive(id string) bool {
	c, rid, err := s.connOf(id)
	if err != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	return r != nil && r.info.State != proto.StateEnded
}

// SessionRaw is what the relay itself says of a window session id: the relay's id and the
// session's own record (its name is the relay's, not the window's label).
func (s *Service) SessionRaw(id string) (relay string, info proto.SessionInfo, ok bool) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return "", proto.SessionInfo{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	if r == nil {
		return "", proto.SessionInfo{}, false
	}
	return c.q.ID, r.info, true
}

// RelayWorldOf is the world in the relay's book a session was opened from.
func (s *Service) RelayWorldOf(id string) (relay string, w wire.RelayWorld, rev uint64, ok bool) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return "", wire.RelayWorld{}, 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	if r == nil {
		return "", wire.RelayWorld{}, 0, false
	}
	w, ok = c.recordLocked(rid, r.info)
	return c.q.ID, w, c.worlds.book.Rev, ok
}

// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// sessionview.go: a relay session as the window gets it, with the plan's second world id and the
// stable tab key; and the service calls around links (waypointmu docs/design/35 sections 5, 7, 8).
//
// Who keys on what. Three identities exist for a relay tab, and each consumer keeps to one:
//
//   - the window session id "@<sq>/<relay session id>" (SessionView.ID, Join/Split): every API call
//     (input, resize, foreground, scrollback, ack, reconnect, dismiss), the engine's attached world
//     and its window name (attWorld key "host:port @relay"), remote control's Name, notify-click,
//     the command history reference, gmpp. It changes when a reconnect makes a new relay session.
//   - SessionView.TabKey "<holder>|<world>|<ordinal>": what a tab's persistent state should hang
//     on, layouts, tab order and anything that must outlive a reconnect. holder is the relay's
//     announced holder id (its sq id until it announced one), world the local world id when the
//     tab is linked ("w:"), else the relay's record id ("r:"), else the address ("a:"), ordinal
//     the 1-based number among that world's live sessions on the relay. A reconnect that makes a
//     new session id keeps the key (the old id is listed in TabAliases while its ended tab still
//     exists). Nothing but the window's layout code is expected to read it today.
//   - SessionView.LocalWorldID: the local world record (config.World.ID) of the tab, for
//     per-world data on this computer: theme, echo, extensions, pictures, TLS pin, history, login.
//     SessionView.WorldID (engine.SessionInfo.WorldID) stays empty for a relay session: 22 window
//     consumers read it as a local id, and reconnect would change route at once. RelayWorldID is
//     the holder's own record id, an identity on that relay and nothing else.

import (
	"sort"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// SessionView is engine.SessionInfo with the fields a relay session adds. JSON-wise it is the
// session plus these keys, so a window that does not know them reads it as before.
type SessionView struct {
	engine.SessionInfo
	// RelayWorldID is the holder's record id of the world (feature "ids"), Temp that the record
	// was made for this connection.
	RelayWorldID string `json:"relayWorldId,omitempty"`
	Temp         bool   `json:"temp,omitempty"`
	// LocalWorldID is the local world the tab is linked to (or opened as), "" when none.
	LocalWorldID string `json:"localWorldId,omitempty"`
	// Holder is the relay's holder id (its sq id until it announced one).
	Holder     string   `json:"holder,omitempty"`
	TabKey     string   `json:"tabKey,omitempty"`
	TabAliases []string `json:"tabAliases,omitempty"`
}

// Views wraps sessions that have nothing of this (a local engine's).
func Views(in []engine.SessionInfo) []SessionView {
	out := make([]SessionView, len(in))
	for i, s := range in {
		out[i] = SessionView{SessionInfo: s}
	}
	return out
}

func (c *conn) localWorldLocked(rid string, r *rsess) string {
	if w := c.s.links.worldOfRecord(c.q.ID, r.info.WorldID); w != "" {
		return w
	}
	return c.s.links.tied(c.pre.id(rid))
}

func (c *conn) worldKeyLocked(rid string, r *rsess) string {
	if w := c.localWorldLocked(rid, r); w != "" {
		return "w:" + w
	}
	if r.info.WorldID != "" {
		return "r:" + r.info.WorldID
	}
	return "a:" + strings.ToLower(r.info.Host) + ":" + strconv.Itoa(r.info.Port) + "|" + strings.ToLower(r.info.Name)
}

// ordinalsLocked numbers the sessions not numbered yet: the smallest number no other live session
// of the same world has, so a reconnect (the old session ended) takes the old one's place and
// closing tab 1 does not renumber tab 2. The numbers are kept for as long as the session is.
func (c *conn) ordinalsLocked() {
	if c.ords == nil {
		c.ords = map[string]int{}
	}
	for _, rid := range c.order {
		if _, ok := c.ords[rid]; ok {
			continue
		}
		r := c.sess[rid]
		if r == nil {
			continue
		}
		key := c.worldKeyLocked(rid, r)
		used := map[int]bool{}
		for o, n := range c.ords {
			if x := c.sess[o]; o != rid && x != nil && x.info.State != proto.StateEnded && c.worldKeyLocked(o, x) == key {
				used[n] = true
			}
		}
		n := 1
		for used[n] {
			n++
		}
		c.ords[rid] = n
	}
}

// viewLocked is a session as the window gets it (c.mu held).
func (c *conn) viewLocked(rid string, r *rsess) SessionView {
	c.ordinalsLocked()
	v := SessionView{SessionInfo: c.infoLocked(rid, r), RelayWorldID: r.info.WorldID, Temp: r.info.Temp}
	v.LocalWorldID = c.localWorldLocked(rid, r)
	v.Holder = c.s.links.holderKey(c.q.ID)
	v.TabKey = v.Holder + "|" + c.worldKeyLocked(rid, r) + "|" + strconv.Itoa(c.ords[rid])
	for _, o := range c.order {
		if x := c.sess[o]; o != rid && x != nil && !x.gone && c.tabKeyLocked(o, x) == v.TabKey {
			v.TabAliases = append(v.TabAliases, c.pre.id(o))
		}
	}
	return v
}

func (c *conn) tabKeyLocked(rid string, r *rsess) string {
	return c.s.links.holderKey(c.q.ID) + "|" + c.worldKeyLocked(rid, r) + "|" + strconv.Itoa(c.ords[rid])
}

func (c *conn) viewsLocked() []SessionView {
	var out []SessionView
	for _, rid := range c.order {
		if r := c.sess[rid]; r != nil && !r.gone && !c.dismissed[rid] {
			out = append(out, c.viewLocked(rid, r))
		}
	}
	return out
}

// SessionViews lists the attached engines' sessions with the link fields.
func (s *Service) SessionViews() []SessionView {
	s.mu.Lock()
	cs := s.connList()
	s.mu.Unlock()
	var out []SessionView
	for _, c := range cs {
		c.mu.Lock()
		out = append(out, c.viewsLocked()...)
		c.mu.Unlock()
	}
	return out
}

// SessionView is one session as the window gets it.
func (s *Service) SessionView(id string) (SessionView, bool) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return SessionView{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	if r == nil {
		return SessionView{}, false
	}
	return c.viewLocked(rid, r), true
}

// TabKeyOf is the stable tab key of a window session id, and SessionOfTab the current session of a
// tab key (the live one, else the newest) so a layout saved under the key finds its tab again.
func (s *Service) TabKeyOf(id string) string {
	v, _ := s.SessionView(id)
	return v.TabKey
}

func (s *Service) SessionOfTab(key string) string {
	best := ""
	for _, v := range s.SessionViews() {
		if v.TabKey != key {
			continue
		}
		if v.State != proto.StateEnded {
			return v.ID
		}
		best = v.ID
	}
	return best
}

// ---- links ----

// HolderID is the id links name the relay sq by: its announced holder id, else sq itself.
func (s *Service) HolderID(sq string) string { return s.links.holderKey(sq) }

// RelayOfHolder is the sq id of the relay a link's holder names ("" when none is known).
func (s *Service) RelayOfHolder(holder string) string { return s.links.sqOf(holder) }

// LinkOf is a local world's link.
func (s *Service) LinkOf(world string) (Link, bool) { return s.links.link(world) }

// FollowLink is the relay and record a local world's link leads to now: ok only for a link that is
// not broken, to a relay that is paired on this device.
func (s *Service) FollowLink(world string) (relay, record string, ok bool) {
	l, has := s.links.link(world)
	if !has || l.Broken != "" || l.RecordID == "" {
		return "", "", false
	}
	sq := s.links.sqOf(l.Holder)
	if sq == "" || s.conn(sq) == nil {
		return "", "", false
	}
	return sq, l.RecordID, true
}

// SetLink links a local world to a relay record. holder is the relay's holder id or sq id.
func (s *Service) SetLink(world, holder, record string) error {
	if err := s.links.setLink(world, holder, record); err != nil {
		return err
	}
	s.reemit()
	return nil
}

// ClearLink unlinks a local world: nothing else moves. It reports whether there was a link.
func (s *Service) ClearLink(world string) bool {
	ok := s.links.clearLink(world)
	if ok {
		s.reemit()
	}
	return ok
}

// reemit tells the window every session again (their local world may have changed).
func (s *Service) reemit() {
	s.mu.Lock()
	cs := s.connList()
	s.mu.Unlock()
	for _, c := range cs {
		c.emitSessions()
	}
}

// TieSession ties a relay tab to a local world for as long as the tab lives. persist also stores a
// link to the session's relay record when the relay sent one (the person saved or linked the world).
func (s *Service) TieSession(id, world string, persist bool) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	var rec string
	c.mu.Lock()
	if r := c.sess[rid]; r != nil {
		rec = r.info.WorldID
	}
	c.mu.Unlock()
	if persist && rec != "" {
		if err := s.links.setLink(world, c.q.ID, rec); err != nil {
			return err
		}
	}
	s.links.tie(id, world)
	c.emitSessions()
	return nil
}

// UntieSession forgets a tab's tie (the world was deleted).
func (s *Service) UntieSession(id string) { s.links.untie(id) }

// SessionWorlds maps the open relay tabs to the local world each is linked to or opened as.
func (s *Service) SessionWorlds() map[string]string {
	out := map[string]string{}
	for _, v := range s.SessionViews() {
		if v.LocalWorldID != "" {
			out[v.ID] = v.LocalWorldID
		}
	}
	return out
}

// SessionOfWorld is a live session of the local world on a relay, among those tied or linked to it.
func (s *Service) SessionOfWorld(world, relay string) string {
	for _, v := range s.SessionViews() {
		if q, _, ok := Split(v.ID); ok && q == relay && v.LocalWorldID == world && v.State != proto.StateEnded {
			return v.ID
		}
	}
	return ""
}

// HeldByRecord is the live session a relay holds of one of its records.
func (s *Service) HeldByRecord(relay, record string) (engine.SessionInfo, bool) {
	c := s.conn(relay)
	if c == nil || record == "" {
		return engine.SessionInfo{}, false
	}
	c.mu.Lock()
	for _, rid := range c.order {
		r := c.sess[rid]
		if r == nil || r.info.WorldID != record || r.info.State == proto.StateEnded {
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

// RecordName is the name of a record in a relay's book as last read ("" when the book has none
// of that id, or was not read).
func (s *Service) RecordName(relay, record string) (string, bool) {
	c := s.conn(relay)
	if c == nil || record == "" {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, w := range c.worlds.book.Worlds {
		if w.ID == record {
			return w.Name, true
		}
	}
	return "", false
}

// Links lists every link with its state for the window: linked, broken (forgotten relay, deleted
// record) or broken-offline (the relay cannot be reached now).
func (s *Service) Links() []LinkInfo {
	links, holders := s.links.snapshot()
	out := make([]LinkInfo, 0, len(links))
	for w, l := range links {
		li := LinkInfo{LocalWorldID: w, Holder: l.Holder, RecordID: l.RecordID, State: LinkLinked}
		sq := ""
		if _, ok := holders[l.Holder]; ok {
			sq = l.Holder
		} else {
			for k, h := range holders {
				if h.HolderID != "" && h.HolderID == l.Holder && (sq == "" || k < sq) {
					sq = k
				}
			}
		}
		if sq != "" {
			if q := s.relayConfig(sq); q != nil {
				li.Relay, li.RelayName = q.ID, q.Name
			} else {
				li.RelayName = holders[sq].Name
			}
		}
		switch {
		case l.Broken != "":
			li.State, li.Reason = LinkBroken, l.Broken
		case li.Relay == "":
			li.State, li.Reason = LinkBroken, BrokenForgotten
		default:
			if c := s.conn(li.Relay); c != nil {
				switch c.state().State {
				case SqUnreachable, SqDisconnected, SqRefused:
					li.State, li.Reason = LinkBrokenOffline, "the relay cannot be reached now"
				}
			}
		}
		out = append(out, li)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LocalWorldID < out[j].LocalWorldID })
	return out
}

// PruneLinks drops the links of local worlds that no longer exist.
func (s *Service) PruneLinks(exists func(string) bool) { s.links.prune(exists) }

// MarkUnresolved keeps a shortcut the relay's book could not resolve as a broken link, to try
// again at the next attach.
func (s *Service) MarkUnresolved(world, relay, name string) {
	s.links.markUnresolved(world, s.links.holderKey(relay), name)
}

func (s *Service) relayConfig(sq string) *struct{ ID, Name string } {
	for _, q := range s.o.Config.Squatters() {
		if q.ID == sq {
			return &struct{ ID, Name string }{q.ID, q.Name}
		}
	}
	return nil
}

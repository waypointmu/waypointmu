// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// worlds.go: a relay's worlds in the World manager (waypointmu docs/design/27): each paired relay
// is a group there, showing the worlds defined on the relay, read live over ext.head (worlds.list)
// and kept current by its change events (worlds.changed), whoever made the change: the relay's own
// terminal, its scripts, or a window. A window whose device is paired as admin may add, change,
// rename and delete them (the relay applies the edit and tells every window); otherwise they are
// read-only and can only be connected. Opening one attaches to its session when the relay holds it
// connected, and otherwise asks the relay to connect its own world (/connect -r).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
)

// RelayBook is a relay's worlds as the window shows them: the payload of the "relay-worlds" event
// and RelayWorlds' answer (frontend: RelayBook).
type RelayBook struct {
	Relay  string            `json:"relay"` // the relay's id
	Worlds []wire.RelayWorld `json:"worlds"`
	Groups []string          `json:"groups"`
	Rev    uint64            `json:"rev"`
	// Role is this device's link role there: only admin edits.
	Role string `json:"role,omitempty"`
	// IDs says the relay serves record ids (feature worldids): a book that lacks a record then
	// means the record is gone, and a shortcut's name can be resolved to an id.
	IDs bool `json:"ids,omitempty"`
	// Error says why the list is not available (the relay is not connected, or too old).
	Error string `json:"error,omitempty"`
}

// RelayWorldRenamed is the payload of the "relay-world-renamed" event, and what
// Options.OnRelayWorldRenamed is told: local shortcuts follow it.
type RelayWorldRenamed struct {
	Relay string `json:"relay"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// ErrNotAdmin is an edit's refusal before anything is sent: this device is not the relay's admin.
var ErrNotAdmin = errors.New("only a device paired as admin can change a relay's worlds: they are read-only here")

// worldsBook is a conn's copy of its relay's book (under c.mu).
type worldsBook struct {
	have    bool
	book    RelayBook
	loading bool
}

// worldsChanged applies a change the link delivered (on the link's goroutine: listing again runs on
// a goroutine of its own, as it waits for the relay).
func (c *conn) worldsChanged(ch wire.WorldsChange) {
	c.mu.Lock()
	b := &c.worlds
	switch {
	case ch.Op == wire.WorldsOpReset, !b.have, ch.Rev != 0 && ch.Rev != b.book.Rev+1:
		// a new connection, a resync, or a change missed: list again
		c.mu.Unlock()
		go c.loadWorlds()
		return
	}
	ws := b.book.Worlds
	drop := func(name string) {
		ws = slices.DeleteFunc(ws, func(w wire.RelayWorld) bool { return strings.EqualFold(w.Name, name) })
	}
	switch ch.Op {
	case wire.WorldsOpDelete:
		drop(ch.Name)
	case wire.WorldsOpRename:
		drop(ch.OldName)
		fallthrough
	case wire.WorldsOpPut:
		drop(ch.Name)
		if ch.World != nil {
			ws = append(ws, *ch.World)
		}
	}
	sortRelayWorlds(ws)
	b.book.Worlds, b.book.Rev = ws, ch.Rev
	b.book.Groups = mergeGroups(b.book.Groups, ws)
	book := c.bookLocked()
	c.mu.Unlock()
	c.s.emit("relay-worlds", book)
	c.bookRead(book)
	c.emitSessions()
	if ch.Op == wire.WorldsOpRename && ch.OldName != "" {
		r := RelayWorldRenamed{Relay: c.q.ID, From: ch.OldName, To: ch.Name}
		c.s.emit("relay-world-renamed", r)
		if f := c.s.o.OnRelayWorldRenamed; f != nil {
			f(r)
		}
	}
}

func sortRelayWorlds(ws []wire.RelayWorld) {
	slices.SortFunc(ws, func(a, b wire.RelayWorld) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}

// mergeGroups keeps the relay's groups (empty ones too) and adds those its worlds name.
func mergeGroups(groups []string, ws []wire.RelayWorld) []string {
	out := slices.Clone(groups)
	for _, w := range ws {
		if w.Group != "" && !slices.ContainsFunc(out, func(g string) bool { return strings.EqualFold(g, w.Group) }) {
			out = append(out, w.Group)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}

// bookLocked is the book as the window gets it (c.mu held).
func (c *conn) bookLocked() RelayBook {
	b := c.worlds.book
	b.Relay = c.q.ID
	b.IDs = c.link.Has(remote.FeatWorldIDs)
	b.Worlds = slices.Clone(b.Worlds)
	if b.Worlds == nil {
		b.Worlds = []wire.RelayWorld{}
	}
	b.Groups = slices.Clone(b.Groups)
	if b.Groups == nil {
		b.Groups = []string{}
	}
	return b
}

// loadWorlds lists the relay's worlds and tells the window.
func (c *conn) loadWorlds() {
	c.mu.Lock()
	if c.worlds.loading || c.closed {
		c.mu.Unlock()
		return
	}
	c.worlds.loading = true
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(c.s.ctx, 20*time.Second)
	l, err := c.link.Worlds(ctx)
	cancel()
	c.mu.Lock()
	c.worlds.loading = false
	if err != nil {
		c.worlds.have = false
		c.worlds.book = RelayBook{Error: c.worldsWhy(err)}
	} else {
		sortRelayWorlds(l.Worlds)
		c.worlds.have = true
		c.worlds.book = RelayBook{Worlds: l.Worlds, Groups: mergeGroups(l.Groups, l.Worlds), Rev: l.Rev, Role: l.Role}
	}
	book := c.bookLocked()
	c.mu.Unlock()
	c.s.emit("relay-worlds", book)
	if err == nil {
		c.bookRead(book)
	}
	c.emitSessions()
}

// bookRead is what a read book means for links (a record the book no longer has breaks its link,
// kept; one that is back mends it) and for the app (shortcut conversion at attach, Options.OnBook).
func (c *conn) bookRead(b RelayBook) {
	ids := map[string]bool{}
	for _, w := range b.Worlds {
		if w.ID != "" {
			ids[w.ID] = true
		}
	}
	if b.IDs {
		c.s.links.checkBook(string(c.pre), ids)
	}
	if f := c.s.o.OnBook; f != nil {
		f(string(c.pre), b)
	}
}

func (c *conn) worldsWhy(err error) string {
	if errors.Is(err, remote.ErrNoWorlds) {
		if c.q.Kind != "" && c.q.Kind != config.KindWPMU {
			return c.q.Name + " does not share its world list with this window"
		}
		return c.q.Name + " runs a wpmu too old to share its worlds: update wpmu there"
	}
	return err.Error()
}

// RelayWorlds is a relay's book: the copy kept current by its change events, or (the first time,
// or after a failure) read from the relay. A relay that is not connected answers with Error set.
func (s *Service) RelayWorlds(relay string) (RelayBook, error) {
	c := s.conn(relay)
	if c == nil {
		return RelayBook{}, fmt.Errorf("no paired relay %s", relay)
	}
	c.mu.Lock()
	if c.worlds.have {
		b := c.bookLocked()
		c.mu.Unlock()
		return b, nil
	}
	c.mu.Unlock()
	switch c.link.Info().State {
	case remote.StateAttached, remote.StateDetached:
		c.loadWorlds()
	default:
		return RelayBook{Relay: relay, Worlds: []wire.RelayWorld{}, Groups: []string{},
			Error: c.q.Name + " is not connected"}, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bookLocked(), nil
}

// editable is the conn of a relay this device may edit the worlds of.
func (s *Service) editable(relay string) (*conn, error) {
	c := s.conn(relay)
	if c == nil {
		return nil, fmt.Errorf("no paired relay %s", relay)
	}
	if r := c.link.Info().Role; r != "" && r != wire.RoleAdmin {
		return nil, ErrNotAdmin
	}
	return c, nil
}

// editErr words an edit's refusal for the window.
func (c *conn) editErr(err error) error {
	if wc, ok := errors.AsType[*remote.WorldConflict](err); ok {
		if wc.Current == nil {
			return fmt.Errorf("%s: the world was deleted there meanwhile", c.q.Name)
		}
		return fmt.Errorf("%s: %s was changed there meanwhile (the list shows it as it is now): make your change again", c.q.Name, wc.Current.Name)
	}
	if pe, ok := errors.AsType[*wire.ProtoError](err); ok {
		switch pe.Code {
		case proto.ErrForbidden:
			return ErrNotAdmin
		case proto.ErrBusy:
			return fmt.Errorf("%s: the world is connected there: disconnect it first", c.q.Name)
		}
		return fmt.Errorf("%s: %s", c.q.Name, pe.Message)
	}
	return fmt.Errorf("%s: %w", c.q.Name, c.whyNot(err))
}

func (c *conn) whyNot(err error) error {
	if errors.Is(err, remote.ErrNoWorlds) {
		return errors.New(c.worldsWhy(err))
	}
	return err
}

func (s *Service) editCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(s.ctx, 20*time.Second)
}

// PutRelayWorld asks the relay to add (BaseRev 0) or change one of its worlds.
func (s *Service) PutRelayWorld(relay string, req wire.WorldsPutReq) (wire.WorldsChange, error) {
	c, err := s.editable(relay)
	if err != nil {
		return wire.WorldsChange{}, err
	}
	ctx, cancel := s.editCtx()
	defer cancel()
	res, err := c.link.PutWorld(ctx, req)
	if err != nil {
		if _, ok := errors.AsType[*remote.WorldConflict](err); ok {
			go c.loadWorlds()
		}
		return wire.WorldsChange{}, c.editErr(err)
	}
	return changeOf(res), nil
}

// RenameRelayWorld asks the relay to rename one of its worlds (a connected one keeps its connection).
func (s *Service) RenameRelayWorld(relay string, req wire.WorldsRenameReq) (wire.WorldsChange, error) {
	c, err := s.editable(relay)
	if err != nil {
		return wire.WorldsChange{}, err
	}
	ctx, cancel := s.editCtx()
	defer cancel()
	res, err := c.link.RenameWorld(ctx, req)
	if err != nil {
		return wire.WorldsChange{}, c.editErr(err)
	}
	return changeOf(res), nil
}

// DeleteRelayWorld asks the relay to delete one of its worlds.
func (s *Service) DeleteRelayWorld(relay string, req wire.WorldsDeleteReq) error {
	c, err := s.editable(relay)
	if err != nil {
		return err
	}
	ctx, cancel := s.editCtx()
	defer cancel()
	if _, err := c.link.DeleteWorld(ctx, req); err != nil {
		return c.editErr(err)
	}
	return nil
}

func changeOf(res wire.WorldsRes) wire.WorldsChange {
	if res.Change == nil {
		return wire.WorldsChange{}
	}
	return *res.Change
}

// OpenRelayWorld opens a relay's world in the window: its session when the relay holds it
// connected, otherwise the relay is asked to connect its own world (/connect -r).
func (s *Service) OpenRelayWorld(relay, name string) (engine.SessionInfo, error) {
	c := s.conn(relay)
	if c == nil {
		return engine.SessionInfo{}, fmt.Errorf("no paired relay %s", relay)
	}
	c.mu.Lock()
	held := "" // the session the relay's book says the world is connected as
	for _, w := range c.worlds.book.Worlds {
		if strings.EqualFold(w.Name, name) {
			held = w.Session
		}
	}
	for _, rid := range c.order {
		if r := c.sess[rid]; r != nil && (rid == held || strings.EqualFold(r.info.Name, name)) && r.info.State != proto.StateEnded {
			r.gone = false
			in := c.infoLocked(rid, r)
			c.mu.Unlock()
			c.emitSession(rid)
			return in, nil
		}
	}
	c.mu.Unlock()
	return s.OpenWorld(relay, proto.World{Name: name, Ref: name})
}

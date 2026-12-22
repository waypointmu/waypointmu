// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// worlds.go: the ext.head feature worlds (docs/design/27, "Relay world edits over ext.head"): a
// relay's world book, one source of truth edited from both sides. Every display reads it
// (worlds.list, any role) and hears every change, whoever made it (worlds.changed: the relay's own
// terminal, its scripts, another display); a display paired as admin (D9) may ask for edits
// (worlds.put, worlds.rename, worlds.delete) with the revision of the world it based them on, and
// a stale one is refused (conflict, with the current record). The relay applies an edit as its own
// terminal would and reports the change to every display before it answers the one that asked, so
// the requester updates from worlds.changed like everyone else. Viewers and operators are refused
// edits (forbidden).
//
// The engine side is WorldsHost, whose WorldBook the client implements (wpmu over its TinyFugue
// world list); the head side is Link.Worlds, Link.PutWorld, Link.RenameWorld, Link.DeleteWorld and
// the WorldsChanged payloads a Link delivers to its sink.

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// FeatWorlds is the feature.
const FeatWorlds = "worlds"

// FeatWorldIDs is the feature that adds the holder's record ids to worlds: RelayWorld.ID in the
// list and in changes, WorldsChange.ID, and the optional id of worlds.rename and worlds.delete
// (the name stays for relays and displays without it). It is only served along with FeatWorlds;
// nothing of it is sent to a head that did not agree it, and its ids in a request are ignored.
const FeatWorldIDs = "worldids"

// WorldEdit is one edit a display asked for, as the engine's WorldBook applies it.
type WorldEdit struct {
	Op string // wire.WorldsOpPut, WorldsOpRename, WorldsOpDelete

	// put
	World         wire.RelayWorld // the record (Name is the world); PassSet, Rev, Temp, Session are ignored
	Password      string          // write-only: set when not ""
	ClearPassword bool

	// rename and delete: the world; rename: its new name
	Name, NewName string
	// ID addresses the world by its record id (set only when the display agreed FeatWorldIDs);
	// when set it wins over Name, which is then the record's current name or "".
	ID string

	// BaseRev is the world's revision the edit is based on (put: 0 for a new world).
	BaseRev uint64
	// Save asks for the world file to be written as well.
	Save bool

	Head   head.ID // the display that asked
	Author string  // its name, for worlds.changed and the relay's audit line
}

// WorldEditResult is what a WorldBook reports for an edit it applied.
type WorldEditResult struct {
	Change    wire.WorldsChange
	Saved     bool
	SaveError string
}

// Refusals a WorldBook returns (any other error is answered bad_request with its text).
var (
	ErrWorldNotFound = errors.New("no such world")
	ErrWorldExists   = errors.New("a world with that name exists")
	ErrWorldBusy     = errors.New("the world is connected")
	// ErrNoWorlds is what the head side returns when the engine does not serve the feature.
	ErrNoWorlds = errors.New("the relay does not share its world list (update it to a newer wpmu)")
)

// WorldConflict is the refusal of an edit whose BaseRev is not the world's revision; Current is
// the world as it is now (nil when it does not exist).
type WorldConflict struct{ Current *wire.RelayWorld }

func (*WorldConflict) Error() string {
	return "the world changed since the revision the edit is based on"
}

// WorldBook is a relay's world book as WorldsHost serves it; the client implements it. Both
// methods run on the engine loop.
type WorldBook interface {
	// Worlds returns the book (WorldsHost fills in the asking device's Role).
	Worlds() wire.WorldsList
	// EditWorld applies e as the relay's own terminal would (the live rename included) and, when
	// e.Save or the relay saves world edits, writes its world file. The change must have been
	// reported through WorldsHost.Changed (with e.Author) before it returns: the answer to the
	// display that asked follows the broadcast. Refusals: *WorldConflict, ErrWorldNotFound,
	// ErrWorldExists, ErrWorldBusy.
	EditWorld(e WorldEdit) (WorldEditResult, error)
}

// WorldsHost serves feature worlds for an engine.
type WorldsHost struct {
	// Book is the engine's world book (required).
	Book WorldBook
	// Hub returns the engine's hub; called on the loop.
	Hub func() *head.Hub
}

// WorldsChanged is a change to a relay's world book as heads are posted it: an engine posts it to
// its hub (WorldsHost.Changed), a Link delivers it to its sink (and delivers Op
// wire.WorldsOpReset when changes may have been missed: list again).
type WorldsChanged struct{ wire.WorldsChange }

// worldsAnswer is an answer for one head, posted to it after the change it reports.
type worldsAnswer struct {
	reqID string
	res   wire.WorldsRes
}

// Changed tells every display that agreed the feature that the book changed (on the loop). The
// client calls it for every change, whatever made it.
func (h *WorldsHost) Changed(c wire.WorldsChange) {
	if h == nil || h.Hub == nil {
		return
	}
	if c.Author == "" {
		c.Author = "local"
	}
	if hub := h.Hub(); hub != nil {
		// Reply class: a change is never dropped from a full outbox (they are few)
		hub.Post(head.Message{Class: head.Reply, Payload: WorldsChanged{c}})
	}
}

func roleName(r head.Role) string {
	switch r {
	case head.Viewer:
		return wire.RoleViewer
	case head.Operator:
		return wire.RoleOperator
	}
	return wire.RoleAdmin
}

// worldsErr turns a WorldBook refusal into the error frame for reqID.
func worldsErr(reqID string, err error) wire.ErrorMsg {
	if wc, ok := errors.AsType[*WorldConflict](err); ok {
		e := wire.NewError(reqID, wire.ErrWorldConflict, wc.Error())
		e.Data, _ = json.Marshal(wire.WorldConflictData{Current: wc.Current})
		return e
	}
	switch {
	case errors.Is(err, ErrWorldNotFound):
		return wire.NewError(reqID, wire.ErrWorldNotFound, err.Error())
	case errors.Is(err, ErrWorldExists):
		return wire.NewError(reqID, wire.ErrWorldExists, err.Error())
	case errors.Is(err, ErrWorldBusy):
		return wire.NewError(reqID, proto.ErrBusy, err.Error())
	}
	if pe, ok := errors.AsType[*wire.ProtoError](err); ok {
		e := wire.NewError(reqID, pe.Code, pe.Message)
		e.Data = pe.Data
		return e
	}
	return wire.NewError(reqID, proto.ErrBadRequest, err.Error())
}

// handleWorlds serves worlds.* frames from p (on p's reader goroutine).
func (s *Server) handleWorlds(r *Head, p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	switch t {
	case wire.TWorldsList, wire.TWorldsPut, wire.TWorldsRename, wire.TWorldsDelete:
	default:
		return false, nil
	}
	if !r.Has(FeatWorlds) || s.Worlds == nil || s.Worlds.Book == nil {
		return true, unagreed(t)
	}
	role := RoleOf(p)
	answer := func(res wire.WorldsRes) {
		s.Hub().PostTo(r.id, head.Message{Class: head.Reply, Payload: worldsAnswer{reqID: reqID, res: res}})
	}
	if t == wire.TWorldsList {
		s.Post(func() {
			l := s.Worlds.Book.Worlds()
			if l.Worlds == nil {
				l.Worlds = []wire.RelayWorld{}
			}
			l.Role = roleName(role)
			answer(wire.WorldsRes{List: &l})
		})
		return true, nil
	}
	if role < head.Admin {
		return true, wire.Errf(proto.ErrForbidden, "this device is paired as "+roleName(role)+": changing the relay's worlds needs admin")
	}
	e := WorldEdit{Head: r.id, Author: p.DeviceName()}
	if s.Name != nil {
		e.Author = s.Name(p)
	}
	switch t {
	case wire.TWorldsPut:
		var m wire.WorldsPutReq
		if json.Unmarshal(raw, &m) != nil || m.World.Name == "" || len(m.World.Name) > 128 || len(m.Password) > 256 ||
			len(m.World.Group) > 128 || len(m.World.GameType) > 64 {
			return true, bad(t)
		}
		if m.World.MFile != "" {
			return true, wire.Errf(proto.ErrBadRequest, "a display cannot set a macro file")
		}
		m.World.PassSet, m.World.Rev, m.World.Temp, m.World.Session, m.World.ID = false, 0, false, "", ""
		e.Op, e.World, e.Name, e.Password, e.ClearPassword, e.BaseRev, e.Save =
			wire.WorldsOpPut, m.World, m.World.Name, m.Password, m.ClearPassword, m.BaseRev, m.Save
	case wire.TWorldsRename:
		var m wire.WorldsRenameReq
		if json.Unmarshal(raw, &m) != nil || m.NewName == "" || len(m.Name) > 128 || len(m.NewName) > 128 {
			return true, bad(t)
		}
		if !r.Has(FeatWorldIDs) {
			m.ID = ""
		} else if len(m.ID) > 128 {
			return true, bad(t)
		}
		if m.Name == "" && m.ID == "" {
			return true, bad(t)
		}
		e.ID = m.ID
		e.Op, e.Name, e.NewName, e.BaseRev, e.Save = wire.WorldsOpRename, m.Name, m.NewName, m.BaseRev, m.Save
	case wire.TWorldsDelete:
		var m wire.WorldsDeleteReq
		if json.Unmarshal(raw, &m) != nil || len(m.Name) > 128 {
			return true, bad(t)
		}
		if !r.Has(FeatWorldIDs) {
			m.ID = ""
		} else if len(m.ID) > 128 {
			return true, bad(t)
		}
		if m.Name == "" && m.ID == "" {
			return true, bad(t)
		}
		e.ID = m.ID
		e.Op, e.Name, e.BaseRev, e.Save = wire.WorldsOpDelete, m.Name, m.BaseRev, m.Save
	}
	s.Post(func() {
		res, err := s.Worlds.Book.EditWorld(e)
		if err != nil {
			p.Send(worldsErr(reqID, err))
			return
		}
		ch := res.Change
		answer(wire.WorldsRes{Change: &ch, Saved: res.Saved, SaveError: res.SaveError})
	})
	return true, nil
}

// worldsFrame encodes a worlds payload for r (Deliver); ok is false for other payloads.
func (r *Head) worldsFrame(p any) (frame any, ok bool) {
	switch p := p.(type) {
	case WorldsChanged:
		if r.Has(FeatWorlds) {
			return wire.WorldsChangedMsg{V: proto.Version, T: wire.TWorldsChanged, WorldsChange: stripChange(p.WorldsChange, r.Has(FeatWorldIDs))}, true
		}
		return nil, true
	case worldsAnswer:
		return wire.WorldsResMsg{V: proto.Version, T: wire.TWorldsRes, ReqID: p.reqID, WorldsRes: stripRes(p.res, r.Has(FeatWorldIDs))}, true
	}
	return nil, false
}

// stripWorld removes the record id from a world for a display that did not agree FeatWorldIDs.
func stripWorld(w *wire.RelayWorld) *wire.RelayWorld {
	if w == nil || w.ID == "" {
		return w
	}
	c := *w
	c.ID = ""
	return &c
}

func stripChange(c wire.WorldsChange, ids bool) wire.WorldsChange {
	if !ids {
		c.ID, c.World = "", stripWorld(c.World)
	}
	return c
}

func stripRes(r wire.WorldsRes, ids bool) wire.WorldsRes {
	if ids {
		return r
	}
	if r.Change != nil {
		c := stripChange(*r.Change, false)
		r.Change = &c
	}
	if r.List != nil {
		l := *r.List
		l.Worlds = make([]wire.RelayWorld, len(l.Worlds))
		for i, w := range r.List.Worlds {
			l.Worlds[i] = *stripWorld(&w)
		}
		r.List = &l
	}
	return r
}

// ---- the head side ----

// Worlds lists the relay's world book. ErrNoWorlds: the relay does not serve the feature.
func (l *Link) Worlds(ctx context.Context) (wire.WorldsList, error) {
	res, err := l.worldsReq(ctx, wire.TWorldsList, nil)
	if err != nil {
		return wire.WorldsList{}, err
	}
	if res.List == nil {
		return wire.WorldsList{}, errors.New("the relay answered something else")
	}
	return *res.List, nil
}

// PutWorld asks the relay to add (BaseRev 0) or change a world. It needs the admin link role
// (proto.ErrForbidden otherwise); a stale BaseRev is refused with *WorldConflict.
func (l *Link) PutWorld(ctx context.Context, req wire.WorldsPutReq) (wire.WorldsRes, error) {
	req.World.ID = "" // a put is addressed by name; the relay mints the id
	return l.worldsReq(ctx, wire.TWorldsPut, fields(req))
}

// RenameWorld asks the relay to rename a world (live: a connected world keeps its connection).
func (l *Link) RenameWorld(ctx context.Context, req wire.WorldsRenameReq) (wire.WorldsRes, error) {
	if !l.Has(FeatWorldIDs) {
		req.ID = "" // an older relay knows names only
	}
	return l.worldsReq(ctx, wire.TWorldsRename, fields(req))
}

// DeleteWorld asks the relay to delete a world (a connected one is refused, proto.ErrBusy).
func (l *Link) DeleteWorld(ctx context.Context, req wire.WorldsDeleteReq) (wire.WorldsRes, error) {
	if !l.Has(FeatWorldIDs) {
		req.ID = ""
	}
	return l.worldsReq(ctx, wire.TWorldsDelete, fields(req))
}

func (l *Link) worldsReq(ctx context.Context, t string, f map[string]any) (wire.WorldsRes, error) {
	l.mu.Lock()
	c, agreed := l.c, containsStr(l.agreed, FeatWorlds)
	l.mu.Unlock()
	switch {
	case c == nil:
		return wire.WorldsRes{}, errors.New("not connected to the relay")
	case !agreed:
		return wire.WorldsRes{}, ErrNoWorlds
	}
	v, err := c.RawRequest(ctx, t, f)
	if err != nil {
		if pe, ok := errors.AsType[*wire.ProtoError](err); ok && pe.Code == wire.ErrWorldConflict {
			var d wire.WorldConflictData
			_ = json.Unmarshal(pe.Data, &d)
			return wire.WorldsRes{}, &WorldConflict{Current: d.Current}
		}
		return wire.WorldsRes{}, err
	}
	e, ok := v.(wire.Ext)
	if !ok || e.T != wire.TWorldsRes {
		return wire.WorldsRes{}, errors.New("the relay answered something else")
	}
	var m wire.WorldsResMsg
	if err := json.Unmarshal(e.Raw, &m); err != nil {
		return wire.WorldsRes{}, err
	}
	if m.Change != nil {
		// the relay sent worlds.changed before this answer, but the answer may overtake it on the
		// way to the sink: the sink has the change before the caller hears it was made
		l.worldsChanged(*m.Change)
	}
	return m.WorldsRes, nil
}

// worldsChanged delivers one change to the sink once (the broadcast and the requester's answer
// both carry it): a change whose book revision was delivered already is skipped.
func (l *Link) worldsChanged(c wire.WorldsChange) {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	if c.Op == wire.WorldsOpReset {
		l.worldsRev = 0
	} else if c.Rev != 0 {
		if c.Rev <= l.worldsRev {
			return
		}
		l.worldsRev = c.Rev
	}
	l.deliver(head.Message{Class: head.Reply, Payload: WorldsChanged{c}})
}

// worldsExt decodes worlds.changed for the sink.
func (l *Link) worldsExt(e wire.Ext) bool {
	if e.T != wire.TWorldsChanged {
		return false
	}
	var m wire.WorldsChangedMsg
	if json.Unmarshal(e.Raw, &m) == nil && m.Op != "" && m.Op != wire.WorldsOpReset {
		l.worldsChanged(m.WorldsChange)
	}
	return true
}

// worldsReset tells the sink that world changes may have been missed (a new connection, a
// resync): it lists the relay's worlds again.
func (l *Link) worldsReset() {
	if l.Has(FeatWorlds) {
		l.worldsChanged(wire.WorldsChange{Op: wire.WorldsOpReset})
	}
}

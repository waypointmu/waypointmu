// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// session.go: the ext.head feature session (docs/design/05-forwarding.md, "Reconnecting a world over
// the link"). A display asks the engine that holds an ended world to connect it again, as
// TinyFugue's /connect of that world would there: session.reconnect {session}, answered with
// SWP's session.created for the new session (or an error). Engines that do not serve the feature
// are older than it: a display says so instead of asking.

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

// FeatSession is the feature.
const FeatSession = "session"

// TReconnect is session.reconnect, to the engine with an id; answered session.created (SWP v1's
// SessionMsg, with reqId) or an error.
const TReconnect = "session.reconnect"

// ReconnectMsg asks the engine to connect an ended session's world again.
type ReconnectMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	ID      string `json:"id,omitempty"`
	Session string `json:"session"`
}

// ErrNoReconnect is what Link.Reconnect returns when the engine does not serve the feature.
var ErrNoReconnect = errors.New("the engine that holds this world is too old to reconnect it from here")

// handleSession serves session.reconnect (on p's reader goroutine): Server.Reconnect may block (it
// waits for the engine), so it runs on a goroutine of its own and answers there.
func (s *Server) handleSession(r *Head, p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	if t != TReconnect {
		return false, nil
	}
	if !r.Has(FeatSession) || s.Reconnect == nil {
		return true, unagreed(t)
	}
	var m ReconnectMsg
	if json.Unmarshal(raw, &m) != nil || m.Session == "" || len(m.Session) > 256 {
		return true, bad(t)
	}
	if RoleOf(p) < head.Operator {
		return true, wire.Errf(proto.ErrForbidden, "this device is paired as a viewer: reconnecting needs operator")
	}
	go func() {
		in, err := s.Reconnect(p, m.Session)
		if err != nil {
			code, msg := proto.ErrBadRequest, err.Error()
			if pe, ok := errors.AsType[*wire.ProtoError](err); ok {
				code, msg = pe.Code, pe.Message
			}
			p.Send(wire.NewError(reqID, code, msg))
			return
		}
		p.Send(wire.SessionMsg{V: proto.Version, T: wire.TSessionCreated, ReqID: reqID, Session: in})
	}()
	return true, nil
}

// Reconnect asks the engine to connect an ended session's world again and returns the session the
// connection is (it may have a new id). ErrNoReconnect: the engine does not serve feature session.
func (l *Link) Reconnect(ctx context.Context, session string) (proto.SessionInfo, error) {
	if !l.Has(FeatSession) {
		return proto.SessionInfo{}, ErrNoReconnect
	}
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return proto.SessionInfo{}, wire.ErrClosed
	}
	v, err := c.RawRequest(ctx, TReconnect, fields(ReconnectMsg{Session: session}))
	if err != nil {
		return proto.SessionInfo{}, err
	}
	in, ok := v.(proto.SessionInfo)
	if !ok {
		return proto.SessionInfo{}, errors.New("the engine answered something else")
	}
	return in, nil
}

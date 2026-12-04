// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"sync"

	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

// Remote DevTools (docs/design/24-execution-contexts.md section 3.5): feature "devtools" carries
// the debug protocol's JSON unchanged. A head sends devtools.cmd; the engine answers with
// devtools.res and sends events as devtools.evt. The engine serves the feature only when it has
// a debug server (Server.Debug); whether a head may open a session is decided per message by its
// role and the host's devtools_remote policy (debug.Allowed).
const (
	FeatDevtools = "devtools"

	TDevtoolsCmd = "devtools.cmd" // to the engine
	TDevtoolsRes = "devtools.res" // to the head: a command's answer
	TDevtoolsEvt = "devtools.evt" // to the head: an event
)

// DevtoolsMsg is the frame of all three messages.
type DevtoolsMsg struct {
	V   int           `json:"v"`
	T   string        `json:"t"`
	Msg debug.Message `json:"msg"`
}

// DebugRole maps a head's role to the debug protocol's.
func DebugRole(r head.Role) debug.Role {
	switch r {
	case head.Local:
		return debug.RoleLocal
	case head.Admin:
		return debug.RoleAdmin
	case head.Operator:
		return debug.RoleOperator
	}
	return debug.RoleViewer
}

// dtPeer is one peer's debug session and the goroutine that serves its commands in order (a
// command waits for the engine loop, so the peer's reader must not).
type dtPeer struct {
	ss  *debug.Session
	q   chan debug.Message
	end chan struct{}
}

type dtState struct {
	mu    sync.Mutex
	peers map[uint64]*dtPeer
}

func (s *Server) devtools(p wire.Peer, r *Head, raw []byte) error {
	if !r.Has(FeatDevtools) || s.Debug == nil {
		return unagreed(TDevtoolsCmd)
	}
	var m DevtoolsMsg
	if json.Unmarshal(raw, &m) != nil || m.Msg.Method == "" {
		return bad(TDevtoolsCmd)
	}
	s.dt.mu.Lock()
	if s.dt.peers == nil {
		s.dt.peers = map[uint64]*dtPeer{}
	}
	dp := s.dt.peers[p.ID()]
	if dp == nil {
		srv := s.Debug()
		if srv == nil {
			s.dt.mu.Unlock()
			return wire.Errf(proto.ErrForbidden, "this engine offers no debugger")
		}
		ss, err := srv.Connect(debug.Principal{Role: DebugRole(RoleOf(p)), Name: p.DeviceName()}, func(dm debug.Message) {
			t := TDevtoolsEvt
			if dm.Method == "" {
				t = TDevtoolsRes
			}
			_ = r.send(DevtoolsMsg{V: proto.Version, T: t, Msg: dm})
		})
		if err != nil {
			s.dt.mu.Unlock()
			de, _ := err.(*debug.Error)
			if de == nil {
				de = &debug.Error{Code: debug.ErrForbidden, Message: err.Error()}
			}
			_ = r.send(DevtoolsMsg{V: proto.Version, T: TDevtoolsRes, Msg: debug.Message{ID: m.Msg.ID, Error: de}})
			return nil
		}
		dp = &dtPeer{ss: ss, q: make(chan debug.Message, 256), end: make(chan struct{})}
		s.dt.peers[p.ID()] = dp
		go dp.serve()
	}
	s.dt.mu.Unlock()
	select {
	case dp.q <- m.Msg:
	default:
		_ = r.send(DevtoolsMsg{V: proto.Version, T: TDevtoolsRes, Msg: debug.Message{ID: m.Msg.ID,
			Error: &debug.Error{Code: debug.ErrUnavailable, Message: "too many debugger commands in flight"}}})
	}
	return nil
}

func (dp *dtPeer) serve() {
	for {
		select {
		case m := <-dp.q:
			dp.ss.Handle(m)
		case <-dp.end:
			return
		}
	}
}

// devtoolsLeft closes a departing peer's debug session.
func (s *Server) devtoolsLeft(p wire.Peer) {
	s.dt.mu.Lock()
	dp := s.dt.peers[p.ID()]
	delete(s.dt.peers, p.ID())
	s.dt.mu.Unlock()
	if dp != nil {
		close(dp.end)
		dp.ss.Close()
	}
}

// ---- the head side ----

// Devtools sends a debug protocol command to the engine (feature devtools). Answers and events
// arrive through LinkConfig.OnDevtools. It reports false when the feature was not agreed.
func (l *Link) Devtools(m debug.Message) bool {
	if !l.Has(FeatDevtools) {
		return false
	}
	l.raw(TDevtoolsCmd, DevtoolsMsg{Msg: m})
	return true
}

func (l *Link) devtoolsIn(raw []byte) {
	var m DevtoolsMsg
	if json.Unmarshal(raw, &m) != nil || l.cfg.OnDevtools == nil {
		return
	}
	l.cfg.OnDevtools(m.Msg)
}

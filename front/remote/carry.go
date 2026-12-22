// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// Carrying a remote head across a restart of the engine that keeps its connection (wpmu's
// /restart; docs/design/05-forwarding.md, "Restart carry"). The connection and its SWP state are
// carried by the wire layer and the backend; what ext.head adds is the head on the hub: the
// agreed features, the display record and the session it looks at. Without it the new process
// would serve the peer as plain SWP: its text keeps flowing, but its widget trees, layouts,
// status rows and keys stop, and model.get goes unanswered.
//
//	old process:  st, ok := srv.Export(p)          // before the exec
//	new process:  srv.Adopt(p, st)                  // when the backend adopts p
//
// Adopt attaches the head again, which queues its snapshot (head.Hub.Attach): the head gets the
// new process's whole model at once, as after a resync.

// headCarryVersion is the version of the exported head state; a newer one is refused.
const headCarryVersion = 1

type headCarry struct {
	V        int             `json:"v"`
	Features []string        `json:"features"`
	Display  json.RawMessage `json:"display,omitempty"` // the last head.display frame
	View     string          `json:"view,omitempty"`
	// GPlus are the sessions whose GMCP+ the head presents (gplus.go).
	GPlus map[string]mux.Caps `json:"gplus,omitempty"`
}

// ErrCarryTooNew is Adopt's answer for a state from a newer engine.
var ErrCarryTooNew = errors.New("remote: head state is from a newer engine")

// Export returns what p's head needs to be adopted by the next process; ok is false when p did
// not agree ext.head.
func (s *Server) Export(p wire.Peer) (json.RawMessage, bool) {
	r := s.Head(p)
	if r == nil {
		return nil, false
	}
	r.mu.Lock()
	hc := headCarry{V: headCarryVersion, Features: slices.Clone(r.feats), Display: slices.Clone(r.display), View: r.view,
		GPlus: maps.Clone(r.g.joins)}
	r.mu.Unlock()
	b, err := json.Marshal(hc)
	if err != nil {
		return nil, false
	}
	return b, true
}

// Adopt makes p, carried from the previous process with its connection, a remote head again:
// the same features (no welcome is sent: the peer already has it), resync armed, attached to the
// hub (which queues the snapshot) with its display record and view applied as if it had just
// sent them.
func (s *Server) Adopt(p wire.Peer, data json.RawMessage) error {
	var hc headCarry
	if err := json.Unmarshal(data, &hc); err != nil {
		return err
	}
	if hc.V > headCarryVersion {
		return ErrCarryTooNew
	}
	agreed := []string{} // features this build no longer serves are dropped
	for _, f := range s.served() {
		if slices.Contains(hc.Features, f) {
			agreed = append(agreed, f)
		}
	}
	id := HeadID(p)
	r := NewHead(id, p, agreed)
	r.display, r.view = hc.Display, hc.View
	if rs, ok := p.(wire.Resyncable); ok && r.Has(FeatResync) {
		frame, _ := json.Marshal(ResyncMsg{V: proto.Version, T: TResync, Reason: "overflow"})
		rs.ArmResync(frame)
	}
	s.mu.Lock()
	if s.peers == nil {
		s.peers = map[uint64]*Head{}
	}
	s.peers[p.ID()] = r
	s.mu.Unlock()
	if s.Locks != nil && r.Has(FeatLock) {
		// A carried head takes part in the lock like a head that just connected: it is known to the
		// manager (so it can be granted control, and its detach is understood) and the manager's
		// changes reach it as lock.changed pushes. No state is announced: the peer has it, and a
		// restart makes no notice (38, section 2).
		s.lockWire()
		if len(s.Locks.Attach(s.lockHead(p))) > 0 {
			s.ScriptsChanged() // a controller that came back within its grace period
		}
	}
	name := p.DeviceName()
	if s.Name != nil {
		name = s.Name(p)
	}
	info := head.Info{ID: id, Kind: head.Remote, Device: p.DeviceID(), Name: name, Role: RoleOf(p), Remote: true, View: hc.View}
	var dm *DisplayMsg
	if len(hc.Display) > 0 && r.Has(FeatDisplay) {
		var m DisplayMsg
		if json.Unmarshal(hc.Display, &m) == nil {
			dm = &m
			info.Display = m.Caps()
			r.SetSound(info.Display.Sound)
		}
	}
	s.Post(func() {
		s.mu.Lock()
		cur := s.peers[p.ID()]
		s.mu.Unlock()
		if cur != r {
			return // gone already
		}
		hub := s.Hub()
		if hub.Attach(r, info) != nil {
			return
		}
		if dm != nil {
			caps := dm.Caps()
			hub.Input(head.Input{Head: id, Kind: head.Caps, Caps: &caps})
		}
		if hc.View != "" {
			hub.Input(head.Input{Head: id, Session: hc.View, Kind: head.Focus})
		}
		if r.Has(FeatGPlus) && s.GPlus != nil && RoleOf(p) >= head.Operator {
			for session, caps := range hc.GPlus {
				s.gplusJoin(r, p, session, caps)
			}
		}
	})
	return nil
}

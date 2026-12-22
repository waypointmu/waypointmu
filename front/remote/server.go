// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/head/control"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/media"
	"github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// Head is a peer that agreed ext.head, as a head.Head on the engine's hub. Deliver runs on the
// hub's writer goroutine for this head and encodes each message the head may see as a frame on
// the peer's bounded queue (wire.Peer.Send never blocks).
type Head struct {
	id    head.ID
	p     wire.Peer
	feats []string
	sound atomic.Bool // its display record says it plays sound (media.cue)

	mu      sync.Mutex
	display json.RawMessage        // the last head.display, as received (Export)
	view    string                 // the last head.view session (Export)
	focus   map[string]ScriptFocus // the last head.scripts sent, per session
	g       ghead                  // feature gplus (gplus.go)
}

// SetSound records whether the head's display plays sound (from its head.display).
func (r *Head) SetSound(on bool) { r.sound.Store(on) }

// NewHead returns the head for peer p with the agreed features.
func NewHead(id head.ID, p wire.Peer, agreed []string) *Head {
	return &Head{id: id, p: p, feats: agreed}
}

// ID implements head.Head.
func (r *Head) ID() head.ID { return r.id }

// Kind implements head.Head.
func (r *Head) Kind() head.Kind { return head.Remote }

// Has reports whether a feature was agreed.
func (r *Head) Has(f string) bool { return slices.Contains(r.feats, f) }

// Close implements head.Head: the hub dropped the head (blocked, gone, closed), so the connection
// goes too. Closing a connection that already ended does nothing.
func (r *Head) Close(reason string) { r.p.Close(reason) }

// ErrGone is what Deliver returns when the peer's connection was dropped.
var ErrGone = errors.New("remote: peer gone")

// Deliver implements head.Head. Payloads it forwards (each only with its feature):
//
//   - ui.Snapshot, *ui.Snapshot: model.snapshot (model)
//   - ui.Update: model.patch (model)
//   - gui.Layout: head.layout (layout)
//   - gui.Event: head.event, with keep for the State class (status) and without it otherwise (notify)
//   - line.Line, *line.Line, gui.Line, gui.Lines: head.lines (lines)
//
// Other payloads are not for remote heads and are skipped. A frame the peer's queue refuses
// while it resyncs is dropped on purpose (the resync re-sends the snapshot); otherwise a refused
// frame means the peer was dropped and the head is gone.
func (r *Head) Deliver(batch []head.Message) error {
	var lines gui.Lines
	flush := func() error {
		if len(lines) == 0 {
			return nil
		}
		err := r.send(LinesMsg{V: proto.Version, T: TLines, Lines: lines})
		lines = nil
		return err
	}
	for _, m := range batch {
		var frame any
		switch p := m.Payload.(type) {
		case line.Line:
			if r.Has(FeatLines) {
				lines = append(lines, gui.LineFrom(p, ""))
			}
			continue
		case *line.Line:
			if p != nil && r.Has(FeatLines) {
				lines = append(lines, gui.LineFrom(*p, ""))
			}
			continue
		case gui.Line:
			if r.Has(FeatLines) {
				lines = append(lines, p)
			}
			continue
		case gui.Lines:
			if r.Has(FeatLines) {
				lines = append(lines, p...)
			}
			continue
		case ui.Snapshot:
			if r.Has(FeatModel) {
				frame = snapshotMsg(p)
			}
		case *ui.Snapshot:
			if p != nil && r.Has(FeatModel) {
				frame = snapshotMsg(*p)
			}
		case ui.Update:
			if r.Has(FeatModel) {
				frame = ModelPatchMsg{V: proto.Version, T: TModelPatch, Update: p}
			}
		case gui.Layout:
			if r.Has(FeatLayout) {
				frame = LayoutMsg{V: proto.Version, T: TLayout, Layout: p}
			}
		case Panels:
			if r.Has(FeatWM) {
				if p.Panels == nil {
					p.Panels = []wm.PanelView{}
				}
				frame = PanelsMsg{V: proto.Version, T: TPanels, Panels: p}
			}
		case WorldsChanged, worldsAnswer:
			frame, _ = r.worldsFrame(p)
		case PkgChanged:
			if r.Has(FeatPkg) {
				frame = PkgChangedMsg{V: proto.Version, T: TPkgChanged, PkgChanged: p}
			}
		case media.Cue:
			// only to a head that agreed media and whose display plays sound
			if r.Has(FeatMedia) && r.sound.Load() {
				f := MediaCueMsg{V: proto.Version, T: TMediaCue, Cue: p}
				if at := p.At; !at.IsZero() {
					f.Ts = at.UnixMilli()
				} else if !m.At.IsZero() {
					f.Ts = m.At.UnixMilli()
				}
				frame = f
			}
		case gui.Event:
			keep := m.Class == head.State
			if (keep && r.Has(FeatStatus)) || (!keep && r.Has(FeatNotify)) {
				data, err := json.Marshal(p.Data)
				if err != nil {
					continue
				}
				frame = EventMsg{V: proto.Version, T: TEvent, Session: m.Session, Key: m.Key, Keep: keep, Name: p.Name, Data: data}
			}
		}
		if frame == nil {
			continue
		}
		if err := flush(); err != nil {
			return err
		}
		if err := r.send(frame); err != nil {
			return err
		}
	}
	return flush()
}

func snapshotMsg(s ui.Snapshot) ModelSnapshotMsg {
	trees := s.Trees
	if trees == nil {
		trees = []ui.TreeSnapshot{}
	}
	return ModelSnapshotMsg{V: proto.Version, T: TModelSnapshot, Trees: trees}
}

func (r *Head) send(frame any) error {
	if r.p.Send(frame) {
		return nil
	}
	if rs, ok := r.p.(wire.Resyncable); ok && rs.Resyncing() {
		return nil
	}
	return ErrGone
}

var _ head.Head = (*Head)(nil)

// ---- the engine side of the extension ----

// Server serves ext.head for a wire.Backend. The backend calls Welcome from its WelcomeExt, Handle
// from its HandleExt and Left from its PeerLeft; everything that touches the hub runs on the
// engine loop through Post.
type Server struct {
	// Features the engine serves (default AllFeatures).
	Features []string
	// Post runs f on the engine loop, without waiting (required).
	Post func(f func())
	// Hub returns the engine's hub; called on the loop only (required).
	Hub func() *head.Hub
	// DetachAll detaches p from every session it is attached to (required for resync): the head
	// then re-attaches each from the last seq it holds. Called on p's reader goroutine.
	DetachAll func(p wire.Peer)
	// Debug returns the engine's debug server; nil (or a nil result) and feature devtools is not
	// served (24-execution-contexts.md section 3.5).
	Debug func() *debug.Server
	dt    dtState

	// Name is the head's name for people: the device's name by default.
	Name func(p wire.Peer) string
	// Pkg serves the pkg feature (package management for the engine's worlds); nil: the feature
	// is not offered.
	Pkg *PkgHost
	// Worlds serves feature worlds (worlds.go: the relay's world book, read by every display and
	// edited by admin displays); nil: the feature is not offered.
	Worlds *WorldsHost
	// GPlus serves feature gplus (gplus.go: a game's GMCP+ passed to the rendering clients); nil:
	// the feature is not offered.
	GPlus *GPlusHost
	// Reconnect serves feature session: connect an ended session's world again, as TinyFugue's
	// /connect of that world would, and return the session the new connection is. It is called on
	// a goroutine of its own and may wait for the engine. nil: the feature is not offered.
	Reconnect func(p wire.Peer, session string) (proto.SessionInfo, error)
	// Capture serves feature capture (capture.go): a quiet read on a session the engine holds,
	// for an attached client's extension (session.Capturer). It is called on the loop for an
	// operator or admin device; it answers ErrCaptureForbidden for a session hidden from the
	// device, session.ErrCaptureEnded for one it does not hold, and calls done exactly once with
	// the lines' plain text. nil: the feature is not offered.
	Capture func(p wire.Peer, session string, cmds []string, o session.CaptureOptions, done func([]string, error))
	// Sessions lists the engine's session ids, on the loop; it serves feature scripts (head.scripts:
	// whose automatic sends go out, scripts.go). nil: the feature is not offered.
	Sessions func() []string
	// Primary is a session's primary head (05 "Focus for scripts": the head whose size the game is
	// told), on the loop; "" falls back to the hub's (head.Hub.Primary). nil: the hub's.
	Primary func(session string) head.ID
	// Locked is the head holding a session's takeover lock (05 "Takeover"), "" for none; nil: the
	// engine has no locks.
	Locked func(session string) head.ID
	// Locks serves feature lock (lock.go): the takeover lock's state machine. When set, Locked is
	// derived from it unless given. nil: the feature is not offered.
	Locks *control.Manager
	// LockKind is the kind of a peer for the lock: control.ActorClient (default) or ActorAdmin.
	LockKind func(p wire.Peer) control.Actor
	// Account is the person behind a peer, for "force from the same account"; default DefaultAccount
	// (one person owns a single-user relay). A multi-user relay must set it.
	Account func(p wire.Peer) string
	// OnLock hears every control change (the CONTROL hook of the engine's scripts, the history
	// record, the audit row), on the goroutine that made it; it must not block.
	OnLock func(control.Change)

	lockOnce sync.Once
	mu       sync.Mutex
	peers    map[uint64]*Head
}

// HeadID is the hub id of a peer's head: its connection id (05: "7").
func HeadID(p wire.Peer) head.ID { return head.ID(strconv.FormatUint(p.ID(), 10)) }

// RoleOf maps a paired device's wire role to a head role (legacy owner devices are admins).
func RoleOf(p wire.Peer) head.Role {
	r := ""
	if rp, ok := p.(wire.Roled); ok {
		r = rp.Role()
	}
	switch r {
	case wire.RoleViewer:
		return head.Viewer
	case wire.RoleOperator:
		return head.Operator
	}
	return head.Admin
}

func (s *Server) served() []string {
	f := AllFeatures
	if s.Features != nil {
		f = s.Features
	}
	if s.Debug == nil || s.Debug() == nil { // no debugger, or the host's devtools_remote is off
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatDevtools })
	}
	if s.Pkg == nil { // no package host: package management is not offered
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatPkg })
	}
	if s.Worlds == nil || s.Worlds.Book == nil { // no world book to share
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatWorlds || x == FeatWorldIDs })
	}
	if s.GPlus == nil || s.GPlus.Mux == nil { // nothing passes GMCP+ on
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatGPlus })
	}
	if s.Reconnect == nil { // the engine cannot reconnect a world for a display
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatSession })
	}
	if s.Capture == nil { // the engine cannot run quiet reads for a display
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatCapture })
	}
	if s.Locks == nil { // no lock state machine
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatLock })
	}
	if s.Sessions == nil { // no session list: whose automatic sends go out is not told
		f = slices.DeleteFunc(slices.Clone(f), func(x string) bool { return x == FeatScripts })
	}
	return f
}

// Welcome negotiates the extension for p: ok is false (and nothing changes) when p did not offer
// it. Otherwise it arms resync on p's connection, attaches p's head to the hub and returns the
// welcome.ext member.
func (s *Server) Welcome(p wire.Peer) (Welcome, bool) {
	ex, ok := p.(wire.Extender)
	if !ok {
		return Welcome{}, false
	}
	agreed, ok := Negotiate(ex.Ext(Name), s.served())
	if !ok {
		return Welcome{}, false
	}
	id := HeadID(p)
	r := NewHead(id, p, agreed)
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
	name := p.DeviceName()
	if s.Name != nil {
		name = s.Name(p)
	}
	info := head.Info{ID: id, Kind: head.Remote, Device: p.DeviceID(), Name: name, Role: RoleOf(p), Remote: true}
	if s.Locks != nil && r.Has(FeatLock) {
		s.lockWire()
		rebound := s.Locks.Attach(s.lockHead(p))
		if len(rebound) > 0 {
			s.ScriptsChanged() // a controller that came back in its grace period: same focus, new head id
		}
		defer s.Post(func() { s.lockAnnounce(r, "") }) // the state is announced to every (re)connection
	}
	s.Post(func() {
		s.mu.Lock()
		cur := s.peers[p.ID()]
		s.mu.Unlock()
		if cur == r { // not gone already
			_ = s.Hub().Attach(r, info)
			s.scriptsNow()
		}
	})
	return Welcome{V: Version, ServerV: Version, ID: string(id), Features: agreed, Limits: DefaultLimits}, true
}

// Head returns p's head, nil when p did not agree the extension.
func (s *Server) Head(p wire.Peer) *Head {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peers[p.ID()]
}

// Left detaches p's head (from PeerLeft).
func (s *Server) Left(p wire.Peer, reason string) {
	s.mu.Lock()
	r := s.peers[p.ID()]
	delete(s.peers, p.ID())
	s.mu.Unlock()
	s.devtoolsLeft(p)
	if r == nil {
		return
	}
	if s.Locks != nil && r.Has(FeatLock) {
		s.Locks.Detach(string(r.id))
	}
	s.Post(func() {
		s.Hub().Detach(r.id, reason)
		if s.GPlus != nil && s.GPlus.Mux != nil {
			s.GPlus.Mux.LeaveAll(string(r.id))
		}
		if s.Sessions != nil {
			s.scriptsNow()
		}
	})
}

// Handle serves one ext.head frame from p (from HandleExt, on p's reader goroutine). handled is
// false for frames that are not ext.head's, or when p did not agree the extension. Frames that
// are answered (pkg.req, pkg.put) need their request id: HandleReq.
func (s *Server) Handle(p wire.Peer, t string, raw []byte) (handled bool, err error) {
	return s.HandleReq(p, t, "", raw)
}

// HandleReq is Handle with the frame's request id (wire.ExtBackend.HandleExt's reqID).
func (s *Server) HandleReq(p wire.Peer, t, reqID string, raw []byte) (handled bool, err error) {
	r := s.Head(p)
	if r == nil {
		return false, nil
	}
	if ok, err := s.handlePkg(r, p, t, reqID, raw); ok {
		return true, err
	}
	if ok, err := s.handleWorlds(r, p, t, reqID, raw); ok {
		return true, err
	}
	if ok, err := s.handleSession(r, p, t, reqID, raw); ok {
		return true, err
	}
	if ok, err := s.handleCapture(r, p, t, reqID, raw); ok {
		return true, err
	}
	if ok, err := s.handleGPlus(r, p, t, reqID, raw); ok {
		return true, err
	}
	if ok, err := s.handleLock(r, p, t, reqID, raw); ok {
		return true, err
	}
	switch t {
	case TDevtoolsCmd:
		return true, s.devtools(p, r, raw)
	case TResynced:
		if s.DetachAll != nil {
			s.DetachAll(p)
		}
		if rs, ok := p.(wire.Resyncable); ok {
			rs.EndResync()
		}
		s.Post(func() {
			s.Hub().Resync(r.id)
			if r.Has(FeatGPlus) && s.GPlus != nil {
				s.GPlus.Mux.Rejoin(string(r.id)) // its GMCP+ messages were dropped too
			}
		})
		return true, nil
	case TModelGet:
		if !r.Has(FeatModel) {
			return true, unagreed(t)
		}
		s.Post(func() { s.Hub().Resync(r.id) })
		return true, nil
	case TDisplay:
		var m DisplayMsg
		if !r.Has(FeatDisplay) {
			return true, unagreed(t)
		}
		if json.Unmarshal(raw, &m) != nil {
			return true, bad(t)
		}
		r.mu.Lock()
		r.display = slices.Clone(raw)
		r.mu.Unlock()
		caps := m.Caps()
		r.SetSound(caps.Sound)
		s.Post(func() {
			s.Hub().SetDisplay(r.id, caps)
			s.Hub().Input(head.Input{Head: r.id, Kind: head.Caps, Caps: &caps})
		})
		return true, nil
	case TView:
		var m ViewMsg
		if !r.Has(FeatView) {
			return true, unagreed(t)
		}
		if json.Unmarshal(raw, &m) != nil {
			return true, bad(t)
		}
		r.mu.Lock()
		prev := r.view
		r.view = m.Session
		r.mu.Unlock()
		if s.Locks != nil && r.Has(FeatLock) && prev != m.Session {
			// the relay's own terminal and admins looking at a session is a level the player is told
			// of (reason admin_view); an ordinary client looking is not
			if h := s.lockHead(p); h.Kind != control.ActorClient {
				if prev != "" {
					_ = s.Locks.SetView(prev, string(r.id), false)
				}
				if m.Session != "" {
					_ = s.Locks.SetView(m.Session, string(r.id), true)
				}
			}
		}
		s.Post(func() {
			s.Hub().SetView(r.id, m.Session)
			s.Hub().Input(head.Input{Head: r.id, Session: m.Session, Kind: head.Focus})
			if s.Sessions != nil {
				s.scriptsNow()
			}
		})
		return true, nil
	}
	in, ok, err := decodeWindow(r, p, t, raw)
	if !ok {
		in, ok, err = s.decodeInput(r, p, t, raw)
	}
	if !ok {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	s.Post(func() { s.Hub().Input(in) })
	return true, nil
}

// decodeInput turns an operator's input frame into hub input.
func (s *Server) decodeInput(r *Head, p wire.Peer, t string, raw []byte) (head.Input, bool, error) {
	var feat string
	switch t {
	case TKey:
		feat = FeatKeys
	case TAct, TCmd:
		feat = FeatAct
	case TTelnetEcho:
		feat = FeatTelnet
	default:
		return head.Input{}, false, nil
	}
	if !r.Has(feat) {
		return head.Input{}, true, unagreed(t)
	}
	if RoleOf(p) < head.Operator {
		return head.Input{}, true, wire.Errf(proto.ErrForbidden, "this device is paired as a viewer: "+t+" needs operator")
	}
	in := head.Input{Head: r.id}
	if sess := inputSession(t, raw); sess != "" {
		if err := s.lockInputOK(r, sess); err != nil {
			return in, true, err
		}
	}
	switch t {
	case TKey:
		var m KeyMsg
		if json.Unmarshal(raw, &m) != nil || m.Key == "" || len(m.Key) > 64 {
			return in, true, bad(t)
		}
		in.Session, in.Kind, in.Key = m.Session, head.Key, m.Key
	case TAct:
		var m ActMsg
		if json.Unmarshal(raw, &m) != nil || m.Tree == "" || m.Node == "" || m.Event == "" {
			return in, true, bad(t)
		}
		in.Session, in.Kind, in.Data = m.Session, head.Click, m.Activation
	case TCmd:
		var m CmdMsg
		if json.Unmarshal(raw, &m) != nil || m.Name == "" {
			return in, true, bad(t)
		}
		in.Session, in.Kind, in.Data = m.Session, head.WorkspaceCmd, gui.Command{Name: m.Name, Args: m.Args}
	case TTelnetEcho:
		var m TelnetEchoMsg
		if json.Unmarshal(raw, &m) != nil || m.Session == "" {
			return in, true, bad(t)
		}
		in.Session, in.Kind, in.Data = m.Session, head.Telnet, m.Local
	}
	return in, true, nil
}

func bad(t string) error { return wire.Errf(proto.ErrBadRequest, "bad "+t) }

func unagreed(t string) error {
	return wire.Errf(proto.ErrBadRequest, t+": its ext.head feature was not agreed on this connection")
}

// inputSession is the session an input frame names ("" when none).
func inputSession(t string, raw []byte) string {
	var m struct {
		Session string `json:"session"`
	}
	_ = json.Unmarshal(raw, &m)
	return m.Session
}

// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// lock.go: the ext.head feature lock, the takeover lock of docs/design/05-forwarding.md ("Takeover")
// as docs/design/38-control-and-observing.md reshapes it: per session exactly one controller and any
// number of observers. The state machine is head/control; this file is its wire.
//
// Why "lock" and not "control": the name `control` is the older control-model feature
// (wire.FeatureControl: control.get/set/state/pending). This feature is separate, lives in ext.head,
// and an old peer, a plain peer of wpmu and a "tf-squatterd" server keep their answers unchanged.
//
// To the engine (all need feature lock; a viewer is refused everything but query and keepalive):
//
//	lock.request   {id, session}          ask for control; granted when free, else error "locked"
//	                                      and the controller is sent lock.requested
//	lock.take      {id, session, force}   take control now; with force from the same account's
//	                                      other head, or (an admin) from a lesser role
//	lock.grant     {id, session, to}      the controller hands control to a head (reason handoff)
//	lock.release   {id, session}          the controller lets go; control returns to the holder
//	lock.query     {id, session?}         state of one session, or of every known one
//	lock.keepalive {session?}             the controller's heartbeat (default: all it controls)
//	lock.observers {id, session, on}      may observers (operator or better) type while another
//	                                      head controls; the controller or an admin sets it
//
// Answers carry reqId and are lock.state {states[]} or an error: forbidden (role), locked (held),
// not_controller, no_such_session, bad_request, denied (the engine refused).
//
// To the head:
//
//	lock.state     {reqId?, states[], leaseMs}   at welcome and after a reconnect (the state is
//	                                             re-announced), and as an answer
//	lock.changed   {session, controller, controllerKind, previous, reason, seq, actor, level, you,
//	               by, wasYou, ts}               every change, to every head that agreed lock
//	lock.requested {session, from}               to the controller: someone asked while it held it
//
// Controller and previous are head ids ("" = the holder, the relay); no device or account name
// travels. seq is per session: a gap means the head missed a change and should lock.query.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/head/control"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// FeatLock is the feature.
const FeatLock = "lock"

// Message types.
const (
	TLockRequest   = "lock.request"
	TLockTake      = "lock.take"
	TLockGrant     = "lock.grant"
	TLockRelease   = "lock.release"
	TLockQuery     = "lock.query"
	TLockKeepalive = "lock.keepalive"
	TLockObservers = "lock.observers"
	TLockState     = "lock.state"     // to the head
	TLockChanged   = "lock.changed"   // to the head
	TLockRequested = "lock.requested" // to the controller
)

// ErrLocked is the error code of a request that found the session held by another head.
const ErrLocked = "locked"

// DefaultAccount is the account of every paired device of a relay that sets no Server.Account: one
// person owns a single-user relay, so their devices may take control from one another with force.
const DefaultAccount = "relay"

// Hub message keys a Link delivers for the lock.
const (
	KeyLock        = "lock"        // LockEvent: a session's control changed or was announced
	KeyLockRequest = "lockrequest" // LockRequest: someone asked for control this head holds
	KeyControlRec  = "controlrec"  // ControlEntry: a control record of the session's history (entry)
	KeyNotice      = "notice"      // control.Notice: a pushed notice outside the stream
)

// LockRequestMsg is every request frame of the feature.
type LockRequestMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	ID      string `json:"id,omitempty"`
	Session string `json:"session,omitempty"`
	Force   bool   `json:"force,omitempty"`
	To      string `json:"to,omitempty"`
	On      bool   `json:"on,omitempty"`
}

// LockState is one session's control as the head is told it.
type LockState struct {
	control.State
}

// LockStateMsg is lock.state.
type LockStateMsg struct {
	V       int             `json:"v"`
	T       string          `json:"t"`
	ReqID   string          `json:"reqId,omitempty"`
	States  []control.State `json:"states"`
	LeaseMs int64           `json:"leaseMs"`
}

// LockChangedMsg is lock.changed.
type LockChangedMsg struct {
	V          int    `json:"v"`
	T          string `json:"t"`
	Session    string `json:"session"`
	Controller string `json:"controller"`
	Kind       string `json:"controllerKind"` // client, relay (the holder) or admin
	Previous   string `json:"previous"`
	Reason     string `json:"reason"`
	Seq        uint64 `json:"seq"`
	Actor      string `json:"actor"`
	Level      string `json:"level,omitempty"`
	You        bool   `json:"you,omitempty"`
	WasYou     bool   `json:"wasYou,omitempty"`
	By         string `json:"by,omitempty"` // the acting head's id ("" for the relay itself): opaque, names no device
	// ClientKind and ClientName say which client acted when it was one (control.Client): its class
	// and the name its player typed for it. Optional; an older engine sends neither.
	ClientKind string `json:"client_kind,omitempty"`
	ClientName string `json:"client_name,omitempty"`
	Ts         int64  `json:"ts"`
}

// LockRequestedMsg is lock.requested.
type LockRequestedMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
	From    string `json:"from"`
}

func lockUnagreed(t string) error { return unagreed(t) }

// lockHead builds the manager's view of a peer.
func (s *Server) lockHead(p wire.Peer) control.Head {
	kind := control.ActorClient
	if s.LockKind != nil {
		kind = s.LockKind(p)
	}
	acct := DefaultAccount
	if s.Account != nil {
		acct = s.Account(p)
	}
	who := wire.ClientOf(p)
	return control.Head{ID: string(HeadID(p)), Role: RoleOf(p), Kind: kind, Account: acct, Device: p.DeviceID(), Class: who.Kind, Name: who.Name}
}

// lockWire attaches the manager's fan-out to the server once.
func (s *Server) lockWire() {
	s.lockOnce.Do(func() {
		s.Locks.Subscribe(s.lockChanged)
		s.Locks.OnRequest(func(session string, from control.Head, to string) {
			s.mu.Lock()
			var r *Head
			for _, h := range s.peers {
				if string(h.id) == to {
					r = h
				}
			}
			s.mu.Unlock()
			if r != nil && r.Has(FeatLock) {
				r.p.Send(LockRequestedMsg{V: proto.Version, T: TLockRequested, Session: session, From: from.ID})
			}
		})
	})
}

// lockChanged sends lock.changed to every head that agreed the feature and lets the engine know.
func (s *Server) lockChanged(c control.Change) {
	s.mu.Lock()
	var targets []*Head
	for _, r := range s.peers {
		if r.Has(FeatLock) {
			targets = append(targets, r)
		}
	}
	s.mu.Unlock()
	kind := string(control.ActorRelay)
	if h, ok := s.Locks.Head(c.Controller); ok && c.Controller != "" {
		kind = string(h.Kind)
		if kind == "" {
			kind = string(control.ActorClient)
		}
	}
	for _, r := range targets {
		id := string(r.id)
		r.p.Send(LockChangedMsg{V: proto.Version, T: TLockChanged, Session: c.Session, Controller: c.Controller, Kind: kind,
			Previous: c.Previous, Reason: string(c.Reason), Seq: c.Seq, Actor: string(c.Actor), Level: string(c.Level),
			You: c.Controller == id && c.Controller != "", WasYou: c.Previous == id && c.Previous != "", By: c.ActorHead, Ts: c.At.UnixMilli(),
			ClientKind: control.CleanKind(c.ActorClass), ClientName: control.CleanName(c.ActorName)})
	}
	if s.OnLock != nil {
		s.OnLock(c)
	}
	s.ScriptsChanged() // the lock holder is the scripts focus
}

// lockAnnounce tells one head the state of every known session (welcome, reconnect).
func (s *Server) lockAnnounce(r *Head, reqID string, sessions ...string) {
	if len(sessions) == 0 && s.Sessions != nil {
		sessions = s.Sessions() // every session the engine has, controlled or not
	}
	states := s.Locks.Snapshot(string(r.id), sessions...)
	if states == nil {
		states = []control.State{}
	}
	r.p.Send(LockStateMsg{V: proto.Version, T: TLockState, ReqID: reqID, States: states, LeaseMs: s.Locks.LeaseMs()})
}

func lockErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, control.ErrForbidden):
		return wire.Errf(proto.ErrForbidden, "this device is paired as a viewer: taking control needs operator")
	case errors.Is(err, control.ErrHeld):
		return wire.Errf(ErrLocked, "another client holds control of this session")
	case errors.Is(err, control.ErrNotHeld):
		return wire.Errf(proto.ErrNotController, "this client does not hold control of the session")
	case errors.Is(err, control.ErrNotObserver):
		return wire.Errf(proto.ErrForbidden, "only the controller or an admin may change this")
	case errors.Is(err, control.ErrNotAllowed):
		return wire.Errf(proto.ErrDenied, err.Error())
	case errors.Is(err, control.ErrNoSuchHead):
		return wire.Errf(proto.ErrBadRequest, "no such head")
	}
	return wire.Errf(proto.ErrInternal, "internal error")
}

// handleLock serves the lock.* requests (on p's reader goroutine).
func (s *Server) handleLock(r *Head, p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	switch t {
	case TLockRequest, TLockTake, TLockGrant, TLockRelease, TLockQuery, TLockKeepalive, TLockObservers:
	default:
		return false, nil
	}
	if !r.Has(FeatLock) || s.Locks == nil {
		return true, lockUnagreed(t)
	}
	var m LockRequestMsg
	if json.Unmarshal(raw, &m) != nil || len(m.Session) > 256 || len(m.To) > 64 {
		return true, bad(t)
	}
	// everything below touches the engine (Sessions, the Backend): it runs on the loop, and the
	// answer or the error is sent from there
	s.Post(func() {
		if err := s.lockDo(r, t, reqID, m); err != nil {
			code, msg := proto.ErrInternal, "internal error"
			if pe, ok := errors.AsType[*wire.ProtoError](err); ok {
				code, msg = pe.Code, pe.Message
			}
			p.Send(wire.NewError(reqID, code, msg))
		}
	})
	return true, nil
}

// lockDo runs one lock request on the loop.
func (s *Server) lockDo(r *Head, t, reqID string, m LockRequestMsg) error {
	id := string(r.id)
	switch t {
	case TLockQuery:
		if m.Session != "" {
			s.lockAnnounce(r, reqID, m.Session)
		} else {
			s.lockAnnounce(r, reqID)
		}
		return nil
	case TLockKeepalive:
		s.Locks.Keepalive(id, m.Session)
		return nil
	}
	if m.Session == "" {
		return bad(t)
	}
	if s.Sessions != nil && !slices.Contains(s.Sessions(), m.Session) {
		return wire.Errf(proto.ErrNoSuchSession, "no such session")
	}
	var err error
	switch t {
	case TLockRequest:
		err = s.Locks.Request(m.Session, id)
	case TLockTake:
		err = s.Locks.Take(m.Session, id, m.Force)
	case TLockGrant:
		err = s.Locks.Grant(m.Session, id, m.To)
	case TLockRelease:
		err = s.Locks.Release(m.Session, id)
	case TLockObservers:
		err = s.Locks.SetObserversType(m.Session, id, m.On)
	}
	if err != nil {
		return lockErr(err)
	}
	s.lockAnnounce(r, reqID, m.Session)
	return nil
}

// lockInputOK says whether head r may send input for session now; ok is true when the feature is not
// in play for it (the engine has no Locks, or the head did not agree: an old peer is never blocked here).
func (s *Server) lockInputOK(r *Head, session string) error {
	if s.Locks == nil || !r.Has(FeatLock) || session == "" {
		return nil
	}
	if !s.Locks.CanType(session, string(r.id)) {
		return wire.Errf(ErrLocked, "another client holds control of this session")
	}
	s.Locks.Touch(session, string(r.id))
	return nil
}

// ---- the head side ----

// LockEvent is a session's control as this display is told it (Key KeyLock, State class). Changed is
// false for an announcement (welcome, reconnect, query) and true for a change.
type LockEvent struct {
	Session    string
	Controller string // head id; "" = the relay
	Kind       string // client, relay or admin
	You        bool   // this display controls
	Reason     string
	Actor      string
	Level      string
	Seq        uint64
	At         time.Time
	Changed    bool
	// Client is which client acted, when the engine said (control.Client; the zero value for none):
	// pass it to control.TextFor with Notice.
	Client control.Client
	// Notice is the activity notice this change makes for this display ("" for none): render it with
	// control.Text and the display's own label for the relay, which it never gets from the wire.
	Notice control.Kind
	// CanLock and CanType are this display's rights now (announcements only).
	CanLock, CanType, ObserversType bool
}

// LockRequest is Key KeyLockRequest: someone asked for control of a session this display controls.
type LockRequest struct{ Session, From string }

// ControlEntry is a control record of a session's history, delivered as an Entry (live, or with
// Key replay from a backlog). It is never line text.
type ControlEntry struct{ proto.ControlRecord }

type linkLock struct {
	mu     sync.Mutex
	states map[string]control.State
	lease  time.Duration
	beat   *time.Timer
}

func (l *Link) lockIn(t string, raw []byte) {
	switch t {
	case TLockState:
		var m LockStateMsg
		if json.Unmarshal(raw, &m) != nil {
			return
		}
		l.lk.mu.Lock()
		if l.lk.states == nil {
			l.lk.states = map[string]control.State{}
		}
		if m.LeaseMs > 0 {
			l.lk.lease = time.Duration(m.LeaseMs) * time.Millisecond
		}
		for _, st := range m.States {
			l.lk.states[st.Session] = st
		}
		l.lk.mu.Unlock()
		for _, st := range m.States {
			l.deliver(head.Message{Class: head.State, Session: st.Session, Key: KeyLock, Payload: LockEvent{Session: st.Session,
				Controller: st.Controller, Kind: string(st.Kind), You: st.You, Seq: st.Seq, CanLock: st.CanLock, CanType: st.CanType,
				ObserversType: st.Observers, At: time.UnixMilli(st.Since)}})
		}
		l.lockBeat()
	case TLockChanged:
		var m LockChangedMsg
		if json.Unmarshal(raw, &m) != nil || m.Session == "" {
			return
		}
		l.lk.mu.Lock()
		if l.lk.states == nil {
			l.lk.states = map[string]control.State{}
		}
		st := l.lk.states[m.Session]
		st.Session, st.Controller, st.Kind, st.You, st.Seq = m.Session, m.Controller, control.Actor(m.Kind), m.You, m.Seq
		l.lk.states[m.Session] = st
		l.lk.mu.Unlock()
		me := ""
		l.mu.Lock()
		me = l.info.HeadID
		l.mu.Unlock()
		ch := control.Change{Session: m.Session, Controller: m.Controller, Previous: m.Previous, Reason: control.Reason(m.Reason),
			Actor: control.Actor(m.Actor), ActorHead: m.By, Level: control.Level(m.Level), Seq: m.Seq}
		ev := LockEvent{Session: m.Session, Controller: m.Controller, Kind: m.Kind, You: m.You, Reason: m.Reason, Actor: m.Actor,
			Level: m.Level, Seq: m.Seq, At: time.UnixMilli(m.Ts), Changed: true,
			Client: control.Client{Kind: m.ClientKind, Name: m.ClientName}}
		if k, ok := control.NoticeFor(ch, me); ok {
			ev.Notice = k
		}
		l.deliver(head.Message{Class: head.State, Session: m.Session, Key: KeyLock, Payload: ev})
		l.lockBeat()
	case TLockRequested:
		var m LockRequestedMsg
		if json.Unmarshal(raw, &m) == nil && m.Session != "" {
			l.deliver(head.Message{Class: head.Ephemeral, Session: m.Session, Key: KeyLockRequest, Payload: LockRequest{Session: m.Session, From: m.From}})
		}
	}
}

// lockBeat keeps the heartbeat running while this display controls any session, at a third of the
// lease the engine announced.
func (l *Link) lockBeat() {
	l.lk.mu.Lock()
	defer l.lk.mu.Unlock()
	hold := false
	for _, st := range l.lk.states {
		hold = hold || st.You
	}
	if !hold {
		if l.lk.beat != nil {
			l.lk.beat.Stop()
			l.lk.beat = nil
		}
		return
	}
	if l.lk.beat != nil {
		return
	}
	every := l.lk.lease / 3
	if every <= 0 {
		every = 15 * time.Second
	}
	var tick func()
	tick = func() {
		l.lk.mu.Lock()
		l.lk.beat = nil
		l.lk.mu.Unlock()
		l.mu.Lock()
		closed := l.closed || l.c == nil
		l.mu.Unlock()
		if closed {
			return
		}
		l.raw(TLockKeepalive, LockRequestMsg{})
		l.lockBeat()
	}
	l.lk.beat = time.AfterFunc(every, tick)
}

// lockReset forgets the lock state when a connection ends (the next welcome announces it again).
func (l *Link) lockReset() {
	l.lk.mu.Lock()
	l.lk.states = nil
	if l.lk.beat != nil {
		l.lk.beat.Stop()
		l.lk.beat = nil
	}
	l.lk.mu.Unlock()
}

// ErrNoLock is what the lock calls return when the engine does not serve the feature.
var ErrNoLock = errors.New("the engine that holds this world has no control lock (it is older than that)")

func (l *Link) lockReq(ctx context.Context, t string, m LockRequestMsg) (control.State, error) {
	if !l.Has(FeatLock) {
		return control.State{}, ErrNoLock
	}
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return control.State{}, wire.ErrClosed
	}
	v, err := c.RawRequest(ctx, t, fields(m))
	if err != nil {
		return control.State{}, err
	}
	e, ok := v.(wire.Ext)
	if !ok || e.T != TLockState {
		return control.State{}, errors.New("the engine answered something else")
	}
	var a LockStateMsg
	if err := json.Unmarshal(e.Raw, &a); err != nil {
		return control.State{}, err
	}
	l.lockIn(TLockState, e.Raw)
	if len(a.States) == 0 {
		return control.State{Session: m.Session}, nil
	}
	return a.States[0], nil
}

// Assume asks for control of a session (lock.request). It is granted at once when no one else holds
// it; otherwise the error's code is "locked" (IsLocked) and the controller is told.
func (l *Link) Assume(ctx context.Context, session string) (control.State, error) {
	return l.lockReq(ctx, TLockRequest, LockRequestMsg{Session: session})
}

// TakeControl takes control now. force takes it from another head of the same account (or, for an
// admin, from a lesser role).
func (l *Link) TakeControl(ctx context.Context, session string, force bool) (control.State, error) {
	return l.lockReq(ctx, TLockTake, LockRequestMsg{Session: session, Force: force})
}

// GrantControl hands control, which this display holds, to another head by id.
func (l *Link) GrantControl(ctx context.Context, session, to string) (control.State, error) {
	return l.lockReq(ctx, TLockGrant, LockRequestMsg{Session: session, To: to})
}

// ReleaseControl lets go of control; it returns to the relay.
func (l *Link) ReleaseControl(ctx context.Context, session string) (control.State, error) {
	return l.lockReq(ctx, TLockRelease, LockRequestMsg{Session: session})
}

// ControlState reads the control of one session ("" for the first of all known).
func (l *Link) ControlState(ctx context.Context, session string) (control.State, error) {
	return l.lockReq(ctx, TLockQuery, LockRequestMsg{Session: session})
}

// SetObserversType sets whether other operators may type while this display controls the session.
func (l *Link) SetObserversType(ctx context.Context, session string, on bool) (control.State, error) {
	return l.lockReq(ctx, TLockObservers, LockRequestMsg{Session: session, On: on})
}

// Controller is the last control state the engine told this display for a session (false when
// none was told: the engine has no lock, or has not announced yet).
func (l *Link) Controller(session string) (control.State, bool) {
	l.lk.mu.Lock()
	defer l.lk.mu.Unlock()
	st, ok := l.lk.states[session]
	return st, ok
}

// ReleaseAll lets go of every session this display controls (a client that is closing, so the next
// start does not meet a lease that outlives it). Best effort: it returns how many it released.
func (l *Link) ReleaseAll(ctx context.Context) int {
	l.lk.mu.Lock()
	var held []string
	for id, st := range l.lk.states {
		if st.You {
			held = append(held, id)
		}
	}
	l.lk.mu.Unlock()
	n := 0
	for _, id := range held {
		if _, err := l.ReleaseControl(ctx, id); err == nil {
			n++
		}
	}
	return n
}

// IsLocked reports whether err is the refusal of a request that found control held.
func IsLocked(err error) bool {
	pe, ok := errors.AsType[*wire.ProtoError](err)
	return ok && pe.Code == ErrLocked
}

// NoticesSince returns the activity notices missed since a time (unix ms), for a sign-in summary.
// An engine that did not agree the feature has none.
func (l *Link) NoticesSince(ctx context.Context, since int64) ([]proto.ControlRecord, error) {
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return nil, wire.ErrClosed
	}
	return c.NoticesSince(ctx, since, 0)
}

// ControlSource answers the script hosts (TF control() and control_mine(), wpmu.world.control) from
// the engine's lock state as this display was told it. session maps the host's world name to the
// engine's session id. An engine that does not serve the lock shares nothing: this client controls
// everything. With the lock, the relay controls when no head does (Mine false: the relay runs the
// game-effect scripts), and this client controls when the engine says so.
func (l *Link) ControlSource(lab control.Labels, session func(world string) (string, bool)) control.Source {
	return control.SourceFunc(func(world string) (control.Info, bool) {
		s, ok := session(world)
		if !ok {
			return control.Info{}, false
		}
		if !l.Has(FeatLock) {
			return control.Info{Mine: true}, true
		}
		st, ok := l.Controller(s)
		switch {
		case !ok:
			return control.Info{}, false
		case st.You:
			return control.Info{Controller: orMe(lab.Mine), Mine: true, Kind: control.ActorClient}, true
		case st.Controller == "":
			return control.Info{Controller: lab.For(control.ActorRelay)}, true
		}
		return control.Info{Controller: lab.For(st.Kind), Kind: st.Kind}, true
	})
}

func orMe(s string) string {
	if s == "" {
		return "me"
	}
	return s
}

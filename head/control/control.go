// SPDX-License-Identifier: GPL-3.0-or-later

// Package control is the shared core of session control (docs/design/38-control-and-observing.md,
// docs/design/05-forwarding.md "Takeover"): per session exactly one controller (the lock holder of
// ext.head's head.lock) and any number of observers. It owns the state machine, the lease and grace
// timers, the rights by role and the fan-out of changes; it does not know any transport.
//
// A host (the squatter in wpmu, a test) supplies a Backend, the engine's side: it says who the
// engine believes controls a session and is asked to enforce each change (stop another head's
// input, run the controller's game-effect scripts). The ext.head server of front/remote and any
// other transport subscribe through Manager.Subscribe and speak the wire.
//
// Names. "Holder" is the process that owns the session (the relay); the holder controls a session
// when no head does. A head is one attached display: an id (the hub id), a role, the account and
// the device behind it. Heads are never named on the wire to others: a change carries head ids and
// the actor's kind, and each client says "the relay" with its own label (38, section 8).
package control

import (
	"errors"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/head"
)

// Reason says why control moved. These are the wire values of lock.changed.reason and of control
// records (38, section 9).
type Reason string

const (
	ReasonAssume       Reason = "assume"        // a head asked for, or took, control
	ReasonRelease      Reason = "release"       // the controller let go
	ReasonLeaseEnded   Reason = "lease_ended"   // the controller stopped answering (lease, or idle)
	ReasonDetached     Reason = "detached"      // the controller left and did not come back within the grace period
	ReasonAdminView    Reason = "admin_view"    // an admin or the relay started or stopped viewing (control unchanged)
	ReasonAdminControl Reason = "admin_control" // an admin took control
	ReasonHandoff      Reason = "handoff"       // the controller handed control to a named head
)

// Actor is the kind of whoever made a change.
type Actor string

const (
	ActorClient Actor = "client" // a client application of the player (a paired device)
	ActorRelay  Actor = "relay"  // the holder itself (its terminal, a timer, a restart)
	ActorAdmin  Actor = "admin"  // an admin of a multi-user relay
)

// Level is how a party stands to a session (38, section 2): background (exists, not looking),
// view (looks, receives the stream), control (holds the lock).
type Level string

const (
	LevelBackground Level = "background"
	LevelView       Level = "view"
	LevelControl    Level = "control"
)

// Errors of requests; the transport maps them to wire codes (Code).
var (
	ErrForbidden   = errors.New("control: this role may not hold control")
	ErrHeld        = errors.New("control: another head holds control")
	ErrNotHeld     = errors.New("control: this head does not hold control")
	ErrNoSuchHead  = errors.New("control: no such head")
	ErrNoSession   = errors.New("control: no such session")
	ErrNotAllowed  = errors.New("control: the engine refused the change")
	ErrNotObserver = errors.New("control: only the controller or an admin may change this")
)

// Head is one attached head as the manager knows it.
type Head struct {
	ID      string
	Role    head.Role
	Kind    Actor  // ActorClient, ActorRelay (the relay's own terminal) or ActorAdmin
	Account string // the person: "" is unknown; force over the same account is allowed
	Device  string // the paired device; a head that comes back with the same device rebinds
	// Class and Name say what sort of client this head is (ClientKinds, "" when unknown) and the
	// name its player gave it ("" by default); they only ever reach another of the player's clients
	// as the optional part of a notice (Client).
	Class string
	Name  string
}

// Backend is the engine's side of control: the squatter implements it. Calls are made without the
// manager's lock held, so a backend may call the manager back from the same goroutine.
type Backend interface {
	// Controller is the head the engine currently lets control the session ("" = the holder).
	Controller(session string) string
	// Request, Release and Take enforce a change the manager has decided: control moves to h
	// (Request, Take) or leaves h for the holder (Release). A non-nil error refuses the change
	// (for example a catalog flag forbids admin control) and nothing moves.
	Request(session string, h Head, reason Reason) error
	Release(session string, h Head, reason Reason) error
	Take(session string, h Head, reason Reason) error
}

// Change is one fact the fan-out carries: lock.changed on the wire, a control record in history.
type Change struct {
	Session    string
	Controller string // the head now in control ("" = the holder)
	Previous   string // the head that was ("" = the holder)
	Reason     Reason
	Actor      Actor  // kind of whoever made the change
	ActorHead  string // that head's id ("" when the relay itself)
	ActorClass string // the actor head's class of client (Head.Class), "" for the relay or unknown
	ActorName  string // the name the player gave the actor's client (Head.Name), "" for none
	Level      Level  // the actor's level after the change (admin_view: view or background)
	Seq        uint64 // per session, 1.., strictly increasing; a gap means a missed change
	At         time.Time
}

// Settings are the timers. A zero field takes its default; a negative Idle disables the idle rule.
type Settings struct {
	Lease time.Duration // the controller must be heard from within this (default 45 s)
	Grace time.Duration // a controller that drops keeps control this long (default 30 s)
	Idle  time.Duration // an attached but silent controller loses control after this (default 10 min, doc 05 head_lock_idle)
}

// DefaultSettings are the defaults.
var DefaultSettings = Settings{Lease: 45 * time.Second, Grace: 30 * time.Second, Idle: 10 * time.Minute}

type sess struct {
	controller  string
	since       time.Time
	lease       time.Time // last heard from the controller (keepalive or input)
	active      time.Time // last input of the controller
	graceUntil  time.Time // set while the controller is detached; zero otherwise
	graceDevice string
	seq         uint64
	typing      bool            // observers may type (the per-session setting)
	viewers     map[string]bool // admin or relay heads viewing (level view)
	requests    map[string]bool // heads that asked while it was held
}

// Manager is the state machine. All methods are safe for concurrent use; subscribers are called
// without the lock held, in the order the changes were made.
type Manager struct {
	// Backend enforces changes (required).
	Backend Backend
	// Now is the clock (tests); default time.Now.
	Now func() time.Time
	// Settings are the timers; zero fields take DefaultSettings.
	Settings Settings
	// ObserversType is the default of the per-session setting: may observers of role operator or
	// better type while another head controls? Default true (shared input is doc 05's default).
	ObserversType *bool

	mu    sync.Mutex
	heads map[string]Head
	sess  map[string]*sess
	subs  []func(Change)
	reqs  []func(session string, from Head, to string)
	out   []func() // deferred notifications, run after unlock in order
}

// New returns a Manager over b.
func New(b Backend) *Manager { return &Manager{Backend: b} }

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) set() Settings {
	s := m.Settings
	if s.Lease == 0 {
		s.Lease = DefaultSettings.Lease
	}
	if s.Grace == 0 {
		s.Grace = DefaultSettings.Grace
	}
	if s.Idle == 0 {
		s.Idle = DefaultSettings.Idle
	}
	return s
}

// LeaseMs is the lease in milliseconds: a controller's head sends lock.keepalive about a third as often.
func (m *Manager) LeaseMs() int64 { return m.set().Lease.Milliseconds() }

// Subscribe registers f for every Change.
func (m *Manager) Subscribe(f func(Change)) {
	m.mu.Lock()
	m.subs = append(m.subs, f)
	m.mu.Unlock()
}

// OnRequest registers f for a request that found the session held: from asked, to is the
// controller's head id. The controller may Grant.
func (m *Manager) OnRequest(f func(session string, from Head, to string)) {
	m.mu.Lock()
	m.reqs = append(m.reqs, f)
	m.mu.Unlock()
}

func (m *Manager) flush() {
	for {
		m.mu.Lock()
		if len(m.out) == 0 {
			m.mu.Unlock()
			return
		}
		f := m.out[0]
		m.out = m.out[1:]
		m.mu.Unlock()
		f()
	}
}

// getLocked returns the session's state, created on first use.
func (m *Manager) getLocked(session string) *sess {
	if m.sess == nil {
		m.sess = map[string]*sess{}
	}
	s := m.sess[session]
	if s == nil {
		typ := true
		if m.ObserversType != nil {
			typ = *m.ObserversType
		}
		s = &sess{typing: typ, viewers: map[string]bool{}, requests: map[string]bool{}}
		m.sess[session] = s
	}
	return s
}

// commitLocked moves control and queues the notification (caller holds m.mu).
func (m *Manager) commitLocked(session string, s *sess, to string, reason Reason, actor Actor, actorHead string, level Level) {
	now := m.now()
	c := Change{Session: session, Controller: to, Previous: s.controller, Reason: reason, Actor: actor,
		ActorHead: actorHead, Level: level, At: now}
	if h, ok := m.heads[actorHead]; ok && actorHead != "" && actor == ActorClient {
		c.ActorClass, c.ActorName = h.Class, CleanName(h.Name)
	}
	s.controller, s.since, s.lease, s.active, s.graceUntil, s.graceDevice = to, now, now, now, time.Time{}, ""
	clear(s.requests)
	s.seq++
	c.Seq = s.seq
	for _, f := range m.subs {
		m.out = append(m.out, func() { f(c) })
	}
}

// ---- heads ----

// Attach registers h. A head that comes back with the Device of a controller that dropped within
// the grace period takes its control again (rebound: true), silently, with no change and no notice;
// its Snapshot says so.
func (m *Manager) Attach(h Head) (rebound []string) {
	m.mu.Lock()
	if m.heads == nil {
		m.heads = map[string]Head{}
	}
	m.heads[h.ID] = h
	now := m.now()
	for name, s := range m.sess {
		if s.controller != "" && !s.graceUntil.IsZero() && h.Device != "" && s.graceDevice == h.Device && now.Before(s.graceUntil) {
			s.controller, s.graceUntil, s.graceDevice, s.lease, s.active = h.ID, time.Time{}, "", now, now
			rebound = append(rebound, name)
		}
	}
	m.mu.Unlock()
	return rebound
}

// Detach drops head id. If it controlled a session, control stays with its device for the grace
// period (it may be a reconnect), then returns to the holder (reason detached); a grace of zero
// from Settings is the default, a negative one returns control at once.
func (m *Manager) Detach(id string) {
	m.mu.Lock()
	h, ok := m.heads[id]
	delete(m.heads, id)
	g := m.set().Grace
	now := m.now()
	for name, s := range m.sess {
		delete(s.viewers, id)
		delete(s.requests, id)
		if s.controller != id {
			continue
		}
		if g < 0 || !ok || h.Device == "" {
			m.commitLocked(name, s, "", ReasonDetached, ActorRelay, "", LevelControl)
			continue
		}
		s.graceUntil, s.graceDevice = now.Add(g), h.Device
	}
	m.mu.Unlock()
	m.flush()
}

// Head returns an attached head.
func (m *Manager) Head(id string) (Head, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.heads[id]
	return h, ok
}

// ---- rights ----

// mayLock is who can hold control: viewer never; operator and admin can (38 section 2). The
// holder's own terminal (ActorRelay) can always.
func mayLock(h Head) bool { return h.Kind == ActorRelay || h.Role >= head.Operator }

// ---- requests ----

func (m *Manager) head(id string) (Head, error) {
	h, ok := m.heads[id]
	if !ok {
		return Head{}, ErrNoSuchHead
	}
	return h, nil
}

func actorOf(h Head) Actor {
	if h.Kind == "" {
		return ActorClient
	}
	return h.Kind
}

// Request asks for control of a session. It is granted at once when no head holds it (the holder
// controls) or head id already does; when another head holds it, ErrHeld is returned, the
// controller is told (OnRequest) and may Grant. Viewers never: ErrForbidden.
func (m *Manager) Request(session, id string) error {
	return m.acquire(session, id, false, false)
}

// Take takes control now. Without force it works only when the session is free (as Request, but
// it never tells a controller); with force it takes control from another head when the taker is
// of the same account as the controller, or is an admin and the controller is not (reason
// admin_control, 38 section 7), else ErrHeld.
func (m *Manager) Take(session, id string, force bool) error {
	return m.acquire(session, id, true, force)
}

func (m *Manager) acquire(session, id string, take, force bool) error {
	m.mu.Lock()
	h, err := m.head(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if !mayLock(h) {
		m.mu.Unlock()
		return ErrForbidden
	}
	s := m.getLocked(session)
	cur := s.controller
	if cur == id {
		s.lease, s.active = m.now(), m.now()
		m.mu.Unlock()
		return nil
	}
	reason := ReasonAssume
	if cur != "" {
		ch, ok := m.heads[cur]
		switch {
		case !ok || !s.graceUntil.IsZero():
			// the controller is gone (in grace): anyone allowed may take over; no approval is needed
		case take && force && ch.Account != "" && ch.Account == h.Account:
		case take && force && h.Role == head.Admin && ch.Role < head.Admin:
			reason = ReasonAdminControl
		default:
			var subs []func(string, Head, string)
			if !take {
				s.requests[id] = true
				subs = m.reqs
			}
			for _, f := range subs {
				m.out = append(m.out, func() { f(session, h, cur) })
			}
			m.mu.Unlock()
			m.flush()
			return ErrHeld
		}
	}
	if h.Kind == ActorAdmin {
		reason = ReasonAdminControl // an admin's control is always audited as such, held or free
	}
	m.mu.Unlock()
	// the engine enforces first; a refusal leaves everything as it was
	if take {
		err = m.Backend.Take(session, h, reason)
	} else {
		err = m.Backend.Request(session, h, reason)
	}
	if err != nil {
		return errors.Join(ErrNotAllowed, err)
	}
	m.mu.Lock()
	s = m.getLocked(session)
	if s.controller == cur { // nothing changed under us
		m.commitLocked(session, s, id, reason, actorOf(h), id, LevelControl)
	}
	m.mu.Unlock()
	m.flush()
	return nil
}

// Grant lets the controller hand control to the named head (reason handoff). Only the controller
// (or, for a controller in grace, anyone allowed) may grant; the receiver needs the rights too.
func (m *Manager) Grant(session, from, to string) error {
	m.mu.Lock()
	fh, err := m.head(from)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	th, err := m.head(to)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	s := m.getLocked(session)
	if s.controller != from {
		m.mu.Unlock()
		return ErrNotHeld
	}
	if !mayLock(th) {
		m.mu.Unlock()
		return ErrForbidden
	}
	m.mu.Unlock()
	if err := m.Backend.Take(session, th, ReasonHandoff); err != nil {
		return errors.Join(ErrNotAllowed, err)
	}
	m.mu.Lock()
	s = m.getLocked(session)
	if s.controller == from {
		m.commitLocked(session, s, to, ReasonHandoff, actorOf(fh), from, LevelControl)
	}
	m.mu.Unlock()
	m.flush()
	return nil
}

// Release lets go: control returns to the holder (reason release). Only the controller may.
func (m *Manager) Release(session, id string) error {
	m.mu.Lock()
	h, err := m.head(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	s := m.getLocked(session)
	if s.controller != id {
		m.mu.Unlock()
		return ErrNotHeld
	}
	m.mu.Unlock()
	if err := m.Backend.Release(session, h, ReasonRelease); err != nil {
		return errors.Join(ErrNotAllowed, err)
	}
	m.mu.Lock()
	s = m.getLocked(session)
	if s.controller == id {
		lv := LevelView
		if !s.viewers[id] {
			lv = LevelBackground
		}
		m.commitLocked(session, s, "", ReasonRelease, actorOf(h), id, lv)
	}
	m.mu.Unlock()
	m.flush()
	return nil
}

// SetView records that head id (an admin or the relay's terminal) looks at the session or stopped
// (reason admin_view). Control does not move; subscribers hear it as a Change with the new level.
func (m *Manager) SetView(session, id string, on bool) error {
	m.mu.Lock()
	h, err := m.head(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	s := m.getLocked(session)
	if s.viewers[id] == on {
		m.mu.Unlock()
		return nil
	}
	if on {
		s.viewers[id] = true
	} else {
		delete(s.viewers, id)
	}
	lv := LevelBackground
	if on {
		lv = LevelView
	}
	c := Change{Session: session, Controller: s.controller, Previous: s.controller, Reason: ReasonAdminView,
		Actor: actorOf(h), ActorHead: id, Level: lv, At: m.now()}
	s.seq++
	c.Seq = s.seq
	for _, f := range m.subs {
		m.out = append(m.out, func() { f(c) })
	}
	m.mu.Unlock()
	m.flush()
	return nil
}

// ---- liveness ----

// Keepalive renews the lease of every session head id controls (lock.keepalive), or of one.
func (m *Manager) Keepalive(id, session string) {
	m.mu.Lock()
	now := m.now()
	for name, s := range m.sess {
		if s.controller == id && (session == "" || session == name) {
			s.lease = now
		}
	}
	m.mu.Unlock()
}

// Touch records input by head id on a session: it renews the controller's lease and idle clock.
func (m *Manager) Touch(session, id string) {
	m.mu.Lock()
	if s := m.sess[session]; s != nil && s.controller == id {
		s.lease, s.active = m.now(), m.now()
	}
	m.mu.Unlock()
}

// Sweep applies the timers at now (the host calls it every second or so, or Run does): a
// controller past its lease, or past the idle limit, or detached past the grace period, loses
// control to the holder. It returns the sessions that changed.
func (m *Manager) Sweep() []string {
	set := m.set()
	m.mu.Lock()
	now := m.now()
	var done []string
	for name, s := range m.sess {
		if s.controller == "" {
			continue
		}
		switch {
		case !s.graceUntil.IsZero():
			if !now.Before(s.graceUntil) {
				m.commitLocked(name, s, "", ReasonDetached, ActorRelay, "", LevelControl)
				done = append(done, name)
			}
		case now.Sub(s.lease) >= set.Lease:
			m.commitLocked(name, s, "", ReasonLeaseEnded, ActorRelay, "", LevelControl)
			done = append(done, name)
		case set.Idle > 0 && now.Sub(s.active) >= set.Idle:
			m.commitLocked(name, s, "", ReasonLeaseEnded, ActorRelay, "", LevelControl)
			done = append(done, name)
		}
	}
	m.mu.Unlock()
	m.flush()
	return done
}

// ---- observers and queries ----

// SetObserversType sets whether observers of role operator or better may type in the session while
// another head controls it. Only the controller, or an admin, may change it.
func (m *Manager) SetObserversType(session, id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, err := m.head(id)
	if err != nil {
		return err
	}
	s := m.getLocked(session)
	if s.controller != id && h.Role < head.Admin {
		return ErrNotObserver
	}
	s.typing = on
	return nil
}

// CanType says whether head id may send input to the session now: the controller always; with the
// holder in control (or the controller in grace) any head of role operator or better; with another
// head in control, an operator or better only when the session lets observers type.
func (m *Manager) CanType(session, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.heads[id]
	if !ok || h.Role < head.Operator {
		return false
	}
	s := m.sess[session]
	if s == nil || s.controller == "" || s.controller == id || !s.graceUntil.IsZero() {
		return true
	}
	return s.typing
}

// Controller is the head holding control ("" = the holder). A controller in its grace period still
// counts: nothing changes under it until the grace ends.
func (m *Manager) Controller(session string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sess[session]; s != nil {
		return s.controller
	}
	return ""
}

// Locked is Controller as a head.ID, the shape of front/remote Server.Locked.
func (m *Manager) Locked(session string) head.ID { return head.ID(m.Controller(session)) }

// State is one session's control as one head is told it (lock.state).
type State struct {
	Session    string `json:"session"`
	Controller string `json:"controller"` // head id, "" = the holder
	Kind       Actor  `json:"controllerKind"`
	You        bool   `json:"you,omitempty"`     // this head controls
	CanLock    bool   `json:"canLock"`           // this head's role may take control
	CanType    bool   `json:"canType"`           // this head may send input now
	Observers  bool   `json:"observersType"`     // observers may type
	Seq        uint64 `json:"seq"`               // the session's last change
	Since      int64  `json:"since,omitempty"`   // unix ms of the last change
	Grace      int64  `json:"graceMs,omitempty"` // time left of a grace period, ms
	Viewers    int    `json:"viewers,omitempty"` // admin or relay heads viewing
}

// Snapshot is the state of the named sessions (all known when none given) as head id sees it.
// A reconnecting head is told this at once (38: reconnect re-announces state).
func (m *Manager) Snapshot(id string, sessions ...string) []State {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.heads[id]
	if len(sessions) == 0 {
		for name := range m.sess {
			sessions = append(sessions, name)
		}
	}
	now := m.now()
	var out []State
	for _, name := range sessions {
		st := State{Session: name, CanLock: mayLock(h), Observers: true}
		if s := m.sess[name]; s != nil {
			st.Controller, st.Seq, st.Observers, st.Viewers = s.controller, s.seq, s.typing, len(s.viewers)
			if !s.since.IsZero() {
				st.Since = s.since.UnixMilli()
			}
			if !s.graceUntil.IsZero() {
				st.Grace = max(0, s.graceUntil.Sub(now).Milliseconds())
			}
		} else if m.ObserversType != nil {
			st.Observers = *m.ObserversType
		}
		st.Kind = ActorRelay
		if c, ok := m.heads[st.Controller]; ok && st.Controller != "" {
			st.Kind = actorOf(c)
		}
		st.You = id != "" && st.Controller == id
		// can-type as CanType, without relocking
		s := m.sess[name]
		st.CanType = h.Role >= head.Operator && (s == nil || s.controller == "" || s.controller == id || !s.graceUntil.IsZero() || s.typing)
		out = append(out, st)
	}
	return out
}

// Adopt installs a carried lease after a restart (38: a restart does not start the grace period
// and makes no notice). The controller keeps its lease clock fresh as of now.
func (m *Manager) Adopt(session, controller string, seq uint64, observersType bool) {
	m.mu.Lock()
	s := m.getLocked(session)
	s.controller, s.seq, s.typing = controller, seq, observersType
	s.since, s.lease, s.active = m.now(), m.now(), m.now()
	s.graceUntil, s.graceDevice = time.Time{}, ""
	m.mu.Unlock()
}

// Export is the lease to carry through a restart.
func (m *Manager) Export() map[string]Carried {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]Carried{}
	for name, s := range m.sess {
		out[name] = Carried{Controller: s.controller, Seq: s.seq, ObserversType: s.typing}
	}
	return out
}

// Carried is one session's lease as it travels through a restart (document 36).
type Carried struct {
	Controller    string `json:"controller,omitempty"`
	Seq           uint64 `json:"seq"`
	ObserversType bool   `json:"observersType"`
}

// Run sweeps every interval until stop is closed.
func (m *Manager) Run(stop <-chan struct{}, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			m.Sweep()
		}
	}
}

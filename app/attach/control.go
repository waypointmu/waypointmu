// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// control.go: who controls a relay's session, as this window is told it (waypointmu
// docs/design/38-control-and-observing.md). The link (front/remote lock.go) speaks the wire and keeps
// the lock heartbeat; this file keeps the window's side:
//
//   - the control state of each session, for the UI (ControlView, the "control" event), with the
//     words for every state so nothing is visual only;
//   - each control notice shown as a system line in the tab, in the owner's wording
//     (head/control.Text) with the relay's name as the label. The wire names no device, and neither
//     does a line here;
//   - a request for control that another client of the player sent (lock.requested): a prompt event for
//     the UI, answered by AnswerControlRequest (accept = GrantControl, decline = nothing is sent);
//   - the calls the player makes: Assume, Release, TakeControl, SetObserversType.
//
// Nothing here changes a session that has no control feature: a relay that does not serve the lock sends
// none of these messages, and the calls answer ErrNoControl.
//
// Choices where the design is silent:
//   - Keepalive. The link's heartbeat (a third of the lease the relay announced, 45 s by default) runs
//     while this window holds a session and stops when it holds none. The lease is the proof that this
//     client still answers; the relay's own idle rule (10 minutes without input) covers a client that is
//     attached but silent, and the relay renews that clock from the input this window sends. So the
//     window sends no extra keepalive for typing. Closing a tab that holds control releases it first.
//   - /assume on a held session is not an error: the relay asks the controller and the line says so.
//   - A replayed or pushed control record shows as a line unless this client made the change itself.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/head/control"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// ErrNoControl is what the control calls answer for a relay older than the control lock.
var ErrNoControl = errors.New("this relay is older than control sharing: there is nothing to take or release")

// Who controls, in a ControlView.
const (
	WhoYou    = "you"    // this window
	WhoRelay  = "relay"  // the relay itself: its terminal, and the scripts that run there
	WhoClient = "client" // another client of the same player
	WhoAdmin  = "admin"  // an admin of a multi-user relay
)

// Lease states in a ControlView.
const (
	LeaseNone  = "none"  // nobody holds a lease: the relay controls
	LeaseHeld  = "held"  // this window controls and renews the lease
	LeaseOther = "other" // another client or an admin controls; the relay watches its lease
	LeaseGrace = "grace" // the controller dropped; control returns to the relay when the grace ends
)

// Levels in a ControlView: the role of this device, or controller while it holds the session.
const (
	LevelViewer     = "viewer"
	LevelOperator   = "operator"
	LevelAdmin      = "admin"
	LevelController = "controller"
)

// leaseMs is the relay's default lease (45 s), shown to the UI; the heartbeat uses what the relay announces.
const leaseMs = 45000

// ControlView is one session's control, for the window. Text is the status segment (what wpmu shows
// as " CONTROL: another client "), "" while the relay controls; Say is the same state as a sentence.
type ControlView struct {
	Session       string `json:"session"` // the window's session id
	Supported     bool   `json:"supported"`
	Who           string `json:"who"`
	Level         string `json:"level"`
	Lease         string `json:"lease"`
	LeaseMs       int64  `json:"leaseMs"`
	GraceMs       int64  `json:"graceMs,omitempty"`
	CanTake       bool   `json:"canTake"` // this device may take control (role operator or better, and not already in control)
	CanRelease    bool   `json:"canRelease"`
	CanType       bool   `json:"canType"`
	ObserversType bool   `json:"observersType"`
	Viewers       int    `json:"viewers,omitempty"`
	Seq           uint64 `json:"seq"`
	Since         int64  `json:"since,omitempty"`
	Text          string `json:"text"`
	Say           string `json:"say"`
	// Pending are the heads that asked for control while this window holds it (opaque ids).
	Pending []string `json:"pending,omitempty"`
}

// ControlRequestEvent is the "control.request" event: another client asks for control this window holds.
type ControlRequestEvent struct {
	Session string `json:"session"`
	From    string `json:"from"` // opaque head id; names no device
	Relay   string `json:"relay"`
	Text    string `json:"text"`
}

// ControlOutcome is a control call's answer: the new state and the line to show (also shown in the tab).
type ControlOutcome struct {
	View ControlView `json:"view"`
	Text string      `json:"text"`
}

// ctlState is a conn's bookkeeping of control, under c.mu.
type ctlState struct {
	seq     map[string]uint64   // the last lock.changed seq seen per session
	seen    map[string]bool     // notices already shown (live change and its stored record are one)
	pending map[string][]string // session -> heads that asked, oldest first
}

func (c *conn) label() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.q.Name
}

// words says who controls in a sentence-ready phrase ("" when the relay does).
func controlWords(who string) string {
	switch who {
	case WhoYou:
		return "you (this window)"
	case WhoAdmin:
		return "an admin"
	case WhoClient:
		return "another client"
	}
	return ""
}

// viewOf builds the view of a relay session from the link's state.
func (c *conn) viewOf(rid string) ControlView {
	v := ControlView{Session: c.pre.id(rid), LeaseMs: leaseMs, Who: WhoRelay, Lease: LeaseNone, ObserversType: true}
	if !c.link.Has(remote.FeatLock) {
		v.Level, v.Say = c.roleLevel(), "This relay does not share control: it runs this session's scripts."
		v.CanType = true
		return v
	}
	v.Supported = true
	st, ok := c.link.Controller(rid)
	v.Level = c.roleLevel()
	if ok {
		v.CanType, v.ObserversType, v.Seq, v.Viewers, v.Since = st.CanType, st.Observers, st.Seq, st.Viewers, st.Since
		switch {
		case st.You:
			v.Who = WhoYou
		case st.Controller == "":
			v.Who = WhoRelay
		case st.Kind == control.ActorAdmin:
			v.Who = WhoAdmin
		default:
			v.Who = WhoClient
		}
		v.GraceMs = st.Grace
		v.CanTake = st.CanLock && !st.You
	} else {
		v.CanType = true
		v.CanTake = v.Level != LevelViewer
	}
	switch {
	case v.Who == WhoYou:
		v.Level, v.Lease, v.CanRelease = LevelController, LeaseHeld, true
	case v.GraceMs > 0:
		v.Lease = LeaseGrace
	case v.Who != WhoRelay:
		v.Lease = LeaseOther
	}
	if w := controlWords(v.Who); w != "" {
		v.Text = " CONTROL: " + w + " "
	}
	v.Say = c.say(v)
	c.mu.Lock()
	v.Pending = append([]string(nil), c.ctl.pending[rid]...)
	c.mu.Unlock()
	return v
}

func (c *conn) roleLevel() string {
	switch c.link.Info().Role {
	case wire.RoleViewer:
		return LevelViewer
	case wire.RoleAdmin:
		return LevelAdmin
	}
	return LevelOperator
}

func (c *conn) say(v ControlView) string {
	relay := c.label()
	switch v.Who {
	case WhoYou:
		return "You control this session. " + relay + " is watching it and runs nothing for it."
	case WhoClient:
		return "Another client controls this session. " + relay + " runs its game scripts only when control comes back."
	case WhoAdmin:
		return "An admin of " + relay + " controls this session."
	}
	if v.Lease == LeaseGrace {
		return "Control is returning to " + relay + "."
	}
	return relay + " controls this session: its scripts run there."
}

// emitControl tells the window a session's control (after a change).
func (c *conn) emitControl(rid string) {
	c.mu.Lock()
	if c.link.Has(remote.FeatLock) {
		c.ctlEver = true
	}
	ever := c.ctlEver
	c.mu.Unlock()
	if !ever {
		return // a relay that never served the lock: the window hears nothing new from it
	}
	c.s.emit("control", c.viewOf(rid))
}

// ---- messages from the link ----

// controlLine is one system line for a session's tab.
func (c *conn) controlLine(rid, text string) head.Message {
	l := gui.LineFrom(line.Line{Session: c.pre.id(rid), Origin: line.Script, Time: time.Now(), Spans: []line.Span{{Text: text}}}, "")
	return head.Message{Class: head.Ephemeral, Session: l.Session, Payload: l}
}

// firstSight records that a notice was shown; false when it was shown before.
func (c *conn) firstSight(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctl.seen == nil {
		c.ctl.seen = map[string]bool{}
	}
	if c.ctl.seen[key] {
		return false
	}
	if len(c.ctl.seen) > 2000 {
		c.ctl.seen = map[string]bool{}
	}
	c.ctl.seen[key] = true
	return true
}

// lockEvent handles a session's announcement or change. It returns the lines to show.
func (c *conn) lockEvent(ev remote.LockEvent) []head.Message {
	rid := ev.Session
	var out []head.Message
	if ev.Changed {
		c.mu.Lock()
		prev := c.ctl.seq[rid]
		if c.ctl.seq == nil {
			c.ctl.seq = map[string]uint64{}
		}
		c.ctl.seq[rid] = ev.Seq
		if !ev.You {
			delete(c.ctl.pending, rid) // whoever asked, this window no longer holds it
		}
		c.mu.Unlock()
		if prev != 0 && ev.Seq > prev+1 {
			go c.requery(rid) // a change was missed: read the state again
		}
		if ev.Notice != "" && c.firstSight(fmt.Sprintf("%s|%d", rid, ev.Seq)) {
			out = append(out, c.controlLine(rid, control.TextFor(ev.Notice, c.label(), ev.Client, true)))
		}
	} else if ev.Seq > 0 {
		c.mu.Lock()
		if c.ctl.seq == nil {
			c.ctl.seq = map[string]uint64{}
		}
		c.ctl.seq[rid] = ev.Seq
		c.mu.Unlock()
	}
	c.emitControl(rid)
	if !ev.You {
		c.s.emit("control.request.closed", map[string]string{"session": c.pre.id(rid)})
	}
	return out
}

// requery reads a session's state again after a gap in the changes.
func (c *conn) requery(rid string) {
	ctx, cancel := context.WithTimeout(c.s.ctx, 10*time.Second)
	defer cancel()
	if _, err := c.link.ControlState(ctx, rid); err == nil {
		c.emitControl(rid)
	}
}

// controlRecord handles a control record of the history (replayed or live) or a pushed notice.
func (c *conn) controlRecord(rec proto.ControlRecord) []head.Message {
	rid := rec.Session
	me := c.link.Info().HeadID
	switch {
	case rec.Kind == "":
		return nil
	case rec.To != "" && rec.To == me:
		return nil // this window took control: it knows
	case rec.From == me && rec.From != "" && (rec.Reason == string(control.ReasonRelease) || rec.Reason == string(control.ReasonHandoff)):
		return nil // this window gave it up
	}
	// "another client took control" and "the relay now controls" are for the connection that was the
	// holder. A record replayed from the history at a start was made for a connection that is gone (the
	// head id is per connection), so a client that never held control, or a relaunch of the one that
	// did, is told nothing: nothing moved from it.
	if k := control.Kind(rec.Kind); (k == control.NoticeMoved || k == control.NoticeRelayHolds) && (rec.From == "" || rec.From != me) {
		return nil
	}
	key := fmt.Sprintf("%s|%d", rid, rec.LockSeq)
	if rec.LockSeq == 0 {
		key = fmt.Sprintf("%s|t%d|%s|%s|%s", rid, rec.Ts, rec.Reason, rec.From, rec.To)
	}
	if !c.firstSight(key) {
		return nil
	}
	text := control.TextFor(control.Kind(rec.Kind), c.label(), control.ClientOf(rec), true)
	if text == "" {
		return nil
	}
	return []head.Message{c.controlLine(rid, text)}
}

// lockRequest handles another client's request for control this window holds.
func (c *conn) lockRequest(r remote.LockRequest) []head.Message {
	rid := r.Session
	c.mu.Lock()
	dup := false
	for _, f := range c.ctl.pending[rid] {
		dup = dup || f == r.From
	}
	if !dup {
		if c.ctl.pending == nil {
			c.ctl.pending = map[string][]string{}
		}
		c.ctl.pending[rid] = append(c.ctl.pending[rid], r.From)
	}
	c.mu.Unlock()
	if dup {
		return nil
	}
	text := "Another client of yours asks for control of this session."
	c.s.emit("control.request", ControlRequestEvent{Session: c.pre.id(rid), From: r.From, Relay: c.label(), Text: text})
	c.emitControl(rid)
	return []head.Message{c.controlLine(rid, "% "+text+" Accept to hand it over, or ignore it.")}
}

// ---- the player's calls ----

func (c *conn) callCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.s.ctx, 15*time.Second)
}

// failure turns a control call's error into the line the player reads.
func (c *conn) failure(err error) error {
	switch {
	case errors.Is(err, remote.ErrNoLock):
		return ErrNoControl
	}
	if pe, ok := errors.AsType[*wire.ProtoError](err); ok && pe.Message != "" {
		return errors.New(pe.Message)
	}
	return err
}

// ControlOf is the control state of a relay session (window id).
func (s *Service) ControlOf(id string) (ControlView, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return ControlView{}, err
	}
	return c.viewOf(rid), nil
}

// ControlViews are the control states of every known relay session.
func (s *Service) ControlViews() []ControlView {
	s.mu.Lock()
	cs := s.connList()
	s.mu.Unlock()
	out := []ControlView{}
	for _, c := range cs {
		c.mu.Lock()
		ids := append([]string(nil), c.order...)
		c.mu.Unlock()
		for _, rid := range ids {
			out = append(out, c.viewOf(rid))
		}
	}
	return out
}

// Assume asks for control of a session (/assume): granted at once when the relay or no one holds it;
// when another client holds it, that client is asked and the line says so.
func (s *Service) Assume(id string) (ControlOutcome, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return ControlOutcome{}, err
	}
	ctx, cancel := c.callCtx()
	defer cancel()
	_, err = c.link.Assume(ctx, rid)
	text := "You now control this session. " + c.label() + " will not run its game scripts for it while you do."
	if remote.IsLocked(err) {
		text, err = "Another client holds control of this session. It has been asked to hand it over.", nil
	}
	if err != nil {
		return ControlOutcome{View: c.viewOf(rid)}, c.failure(err)
	}
	c.emitControl(rid)
	return ControlOutcome{View: c.viewOf(rid), Text: text}, nil
}

// TakeControl takes control now; force takes it from another client of the same player.
func (s *Service) TakeControl(id string, force bool) (ControlOutcome, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return ControlOutcome{}, err
	}
	ctx, cancel := c.callCtx()
	defer cancel()
	if _, err := c.link.TakeControl(ctx, rid, force); err != nil {
		return ControlOutcome{View: c.viewOf(rid)}, c.failure(err)
	}
	c.emitControl(rid)
	return ControlOutcome{View: c.viewOf(rid), Text: "You now control this session."}, nil
}

// Release gives control back to the relay (/release).
func (s *Service) Release(id string) (ControlOutcome, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return ControlOutcome{}, err
	}
	ctx, cancel := c.callCtx()
	defer cancel()
	if _, err := c.link.ReleaseControl(ctx, rid); err != nil {
		return ControlOutcome{View: c.viewOf(rid)}, c.failure(err)
	}
	c.emitControl(rid)
	return ControlOutcome{View: c.viewOf(rid), Text: "You released control. " + c.label() + " controls this session again."}, nil
}

// SetObserversType sets whether other operators may type while this window controls.
func (s *Service) SetObserversType(id string, on bool) (ControlOutcome, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return ControlOutcome{}, err
	}
	ctx, cancel := c.callCtx()
	defer cancel()
	if _, err := c.link.SetObserversType(ctx, rid, on); err != nil {
		return ControlOutcome{View: c.viewOf(rid)}, c.failure(err)
	}
	c.emitControl(rid)
	t := "Other clients can no longer type in this session while you control it."
	if on {
		t = "Other clients may type in this session while you control it."
	}
	return ControlOutcome{View: c.viewOf(rid), Text: t}, nil
}

// AnswerControlRequest answers the prompt of lock.requested: accept hands control to the asking client
// (GrantControl); declining sends nothing, the asker keeps waiting, and the request is forgotten here.
func (s *Service) AnswerControlRequest(id, from string, accept bool) (ControlOutcome, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return ControlOutcome{}, err
	}
	c.mu.Lock()
	var left []string
	known := false
	for _, f := range c.ctl.pending[rid] {
		if f == from {
			known = true
		} else {
			left = append(left, f)
		}
	}
	if c.ctl.pending != nil {
		if len(left) == 0 {
			delete(c.ctl.pending, rid)
		} else {
			c.ctl.pending[rid] = left
		}
	}
	c.mu.Unlock()
	if !accept {
		c.emitControl(rid)
		return ControlOutcome{View: c.viewOf(rid), Text: "You ignored the request. You still control this session."}, nil
	}
	if !known {
		return ControlOutcome{View: c.viewOf(rid)}, errors.New("that request is gone: control moved or the client asked no more")
	}
	ctx, cancel := c.callCtx()
	defer cancel()
	if _, err := c.link.GrantControl(ctx, rid, from); err != nil {
		return ControlOutcome{View: c.viewOf(rid)}, c.failure(err)
	}
	c.emitControl(rid)
	return ControlOutcome{View: c.viewOf(rid), Text: "You handed control to the other client."}, nil
}

// releaseOnClose lets go of control of a session whose tab closes, so the lease does not outlive its tab
// (the link's heartbeat stops once this window holds nothing). Best effort.
func (c *conn) releaseOnClose(rid string) {
	if !c.link.Has(remote.FeatLock) {
		return
	}
	if st, ok := c.link.Controller(rid); !ok || !st.You {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(c.s.ctx, 5*time.Second)
		defer cancel()
		_, _ = c.link.ReleaseControl(ctx, rid)
	}()
}

// ResolveSession finds the attached session a typed name means (/assume <name>): a session's name,
// compared without regard to case, or name#N for the Nth (counting from 1, in the window's order) of
// several sessions of that name. A bare name that two or more sessions share is an error that says
// to use name#N, so nothing is ever taken by a guess.
func (s *Service) ResolveSession(arg string) (string, error) {
	name, nth, hasN := strings.TrimSpace(arg), 0, false
	if i := strings.LastIndex(name, "#"); i > 0 {
		n, err := strconv.Atoi(name[i+1:])
		if err != nil || n < 1 {
			return "", fmt.Errorf("%q: the number after # counts from 1", arg)
		}
		name, nth, hasN = name[:i], n, true
	}
	var ids []string
	for _, si := range s.Sessions() {
		if strings.EqualFold(si.Name, name) {
			ids = append(ids, si.ID)
		}
	}
	switch {
	case len(ids) == 0:
		return "", fmt.Errorf("no session on a relay is named %q", name)
	case hasN && nth > len(ids):
		return "", fmt.Errorf("only %d sessions are named %q", len(ids), name)
	case hasN:
		return ids[nth-1], nil
	case len(ids) > 1:
		return "", fmt.Errorf("%d sessions are named %q: say which, as %s#1 to %s#%d", len(ids), name, name, name, len(ids))
	}
	return ids[0], nil
}

// ControlCommand reports whether a typed line is /assume or /release, with its argument.
func ControlCommand(text string) (cmd, arg string, ok bool) {
	switch c := remote.CommandName(text); c {
	case "assume", "release":
		t := strings.TrimSpace(text)
		_, rest, _ := strings.Cut(t, " ")
		return c, strings.TrimSpace(rest), true
	}
	return "", "", false
}

// controlLinkChanged tells the window the control of every session again when the link's state changed
// (the relay's lock state is forgotten when a connection ends and announced again at the next welcome).
func (c *conn) controlLinkChanged(state string) {
	c.mu.Lock()
	same := c.ctlState == state
	c.ctlState = state
	ids := append([]string(nil), c.order...)
	c.mu.Unlock()
	if same {
		return
	}
	for _, rid := range ids {
		c.emitControl(rid)
	}
}

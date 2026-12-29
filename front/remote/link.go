// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/tlsutil"
	"github.com/waypointmu/waypointmu/swp/wire"
	"github.com/waypointmu/waypointmu/ui"
)

// Link states, squatClient's (a link is what its squatter sessions were attached through).
const (
	StateIdle        = "idle"        // made, never connected
	StateConnecting  = "connecting"  //
	StateAttached    = "attached"    // connected and every session attached: live
	StateDetached    = "detached"    // connected, sessions detached by Suspend: they keep running in the engine
	StateUnreachable = "unreachable" // the connection failed or was lost
	StateClosed      = "closed"      // closed on purpose
)

// Problems of an unreachable link.
const (
	ProblemUnreachable    = "unreachable"
	ProblemFingerprint    = "fingerprint_mismatch"
	ProblemAuth           = "auth_failed"
	ProblemRateLimited    = "rate_limited"
	ProblemConnectionLost = "connection_lost"
)

// Hub message keys a Link delivers besides the engine's own payloads.
const (
	KeyLink    = "link"    // Info: the link's state (Session "")
	KeySession = "session" // proto.SessionInfo: a session's state
	KeyRemoved = "removed" // Removed: a session was dismissed
	KeyGap     = "gap"     // Gap: replay could not cover what the head missed
	KeyLost    = "lost"    // Lost: the relay lost this session's game when it stopped (its kept text follows)
	// KeyReplay marks an Entry that came from an attach's or a resync's backlog rather than live
	// (the game sent it while this head was not getting it); other entries carry no key.
	KeyReplay = "replay"
)

// LinkConfig configures a Link.
type LinkConfig struct {
	// URL is the engine's SWP endpoint: wss://host:port/tfsp (a URL without a path gets /tfsp). ws:// is refused except to a loopback
	// host with InsecureLoopback.
	URL              string
	InsecureLoopback bool
	Key              ed25519.PrivateKey // the device key (required)
	// PairCode is a one-time pairing code; it is sent on the next connect only.
	PairCode   string
	DeviceName string
	ClientName string // default "WaypointMU"
	// Label is the player's own name for this client (hello.label), shown to their other clients
	// when this one takes control; "" by default. Only what the player typed.
	Label string
	// Fingerprint pins the engine's TLS certificate (AA:BB:...). Empty is trust on first use: read
	// Info().Fingerprint after the first connect, confirm it with the person and keep it.
	Fingerprint string
	// Features offered (default AllFeatures).
	Features []string
	// Display is sent as head.display after each connect, and Resize keeps it current.
	Display *display.Caps
	// Sink receives everything as hub messages, on the link's goroutine (required).
	Sink head.Head
	// OnState is called after every state change.
	OnState func(Info)
	// MaxBacklog is the entries asked for per attach (default 5000).
	MaxBacklog int
	// Zlink offers wire feature "zlink" (compression of large frames on this link); the engine
	// decides. Off by default: nothing differs on the wire.
	Zlink bool
	// AutoReconnect makes a lost link connect again by itself, with backoff (1 s doubling to 30 s).
	// Off, the link stays unreachable until Resume or Connect.
	AutoReconnect bool
	// OnDevtools receives the engine's debug protocol answers and events (feature devtools), on the
	// link's goroutine; it must not block.
	OnDevtools func(debug.Message)
	// Now is the clock (tests).
	Now func() time.Time
}

// Info is a link as people see it.
type Info struct {
	State       string `json:"state"`
	Problem     string `json:"problem,omitempty"`
	Message     string `json:"message,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"` // the engine's, seen on the last connect
	Server      string `json:"server,omitempty"`
	DeviceID    string `json:"deviceId,omitempty"`
	Role        string `json:"role,omitempty"`
	HeadID      string `json:"headId,omitempty"`
	// HolderID is the engine's announced stable id (wire feature "ids"; "" when it announced none),
	// so a desktop can relink a relay by it; the Fingerprint stays the fallback.
	HolderID  string              `json:"holderId,omitempty"`
	Features  []string            `json:"features,omitempty"` // agreed ext.head features ([] for a plain SWP engine)
	Sessions  []proto.SessionInfo `json:"sessions"`
	Suspended bool                `json:"suspended,omitempty"`
}

// Removed is the payload for a dismissed session.
type Removed struct{ Session string }

// Lost is the payload of KeyLost: the relay sent its `lost` frame for Session, or closed the link
// with 4410 (Frame is nil then). Frame is the frame's JSON as the relay sent it.
type Lost struct {
	Session string
	Frame   json.RawMessage
}

// Gap is the payload when the ring no longer held what a head missed.
type Gap struct {
	Session string
	Missed  uint64 // entries lost
}

// Link is a head's connection to an engine over SWP with ext.head. It never blocks its caller on
// the network for longer than the context given (Connect, Suspend, Resume) or 10 s (input).
type Link struct {
	cfg LinkConfig

	mu        sync.Mutex
	lostSeen  map[string]bool // sessions whose `lost` frame arrived (their 4410 close adds nothing)
	c         *wire.Client
	info      Info
	last      map[string]uint64 // newest seq delivered per session (the next attach's since)
	attached  map[string]bool
	order     []string // session ids, as the engine listed them
	sessions  map[string]proto.SessionInfo
	suspended bool
	closed    bool
	agreed    []string
	focus     map[string]ScriptFocus // head.scripts per session (scripts.go)
	lk        linkLock               // the control lock as the engine told it (lock.go)
	rule      NAWSRule               // this display's width rule, when it has one (SetNAWSRule)
	size      map[string][2]int      // the window's last size per session (cols, rows): sent again after an attach
	joins     map[string]mux.Caps    // sessions whose GMCP+ this display presents (gplus.go)
	sent      map[string]bool        // joins sent on this connection
	retry     *time.Timer
	backoff   time.Duration

	dmu sync.Mutex // serialises Sink.Deliver

	wmu       sync.Mutex // serialises world changes to the sink (worlds.go)
	worldsRev uint64     // the book revision of the last world change delivered

	inq  chan func(*wire.Client)
	stop chan struct{}
}

// NewLink returns an idle link. Call Connect.
func NewLink(cfg LinkConfig) *Link {
	if cfg.ClientName == "" {
		cfg.ClientName = "WaypointMU"
	}
	if cfg.MaxBacklog <= 0 {
		cfg.MaxBacklog = 5000
	}
	if cfg.Features == nil {
		cfg.Features = AllFeatures
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	l := &Link{cfg: cfg, last: map[string]uint64{}, attached: map[string]bool{}, sessions: map[string]proto.SessionInfo{},
		info: Info{State: StateIdle, Fingerprint: cfg.Fingerprint}, inq: make(chan func(*wire.Client), 256), stop: make(chan struct{})}
	go l.writer()
	return l
}

// Compressed reports whether the connection agreed wire feature "zlink" (large frames compressed).
func (l *Link) Compressed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.c != nil && l.c.HasZlink()
}

// Info returns the link's state.
func (l *Link) Info() Info {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.infoLocked()
}

func (l *Link) infoLocked() Info {
	in := l.info
	in.Sessions = make([]proto.SessionInfo, 0, len(l.order))
	for _, id := range l.order {
		in.Sessions = append(in.Sessions, l.sessions[id])
	}
	in.Features = slices.Clone(in.Features)
	in.Suspended = l.suspended
	return in
}

// Has reports whether an ext.head feature was agreed on the current connection.
func (l *Link) Has(f string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.agreed, f)
}

func (l *Link) deliver(ms ...head.Message) {
	if len(ms) == 0 {
		return
	}
	l.dmu.Lock()
	defer l.dmu.Unlock()
	_ = l.cfg.Sink.Deliver(ms)
}

// setState changes the state (l.mu held) and returns what to do after unlocking.
func (l *Link) setStateLocked(state, problem, msg string) func() {
	l.info.State, l.info.Problem, l.info.Message = state, problem, msg
	in := l.infoLocked()
	return func() {
		l.deliver(head.Message{Class: head.State, Key: KeyLink, Payload: in})
		if l.cfg.OnState != nil {
			l.cfg.OnState(in)
		}
	}
}

// Connect dials the engine, negotiates ext.head and attaches every session from the last seq
// this link holds (unless suspended: then the sessions stay detached). A link that is connected
// already is left as it is.
func (l *Link) Connect(ctx context.Context) error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return wire.ErrClosed
	}
	if l.c != nil {
		l.mu.Unlock()
		return nil
	}
	if l.retry != nil {
		l.retry.Stop()
		l.retry = nil
	}
	after := l.setStateLocked(StateConnecting, "", "")
	cfg := l.cfg
	l.mu.Unlock()
	after()

	c, err := wire.Dial(ctx, withPath(cfg.URL), wire.ClientOptions{Key: cfg.Key, PairCode: cfg.PairCode, DeviceName: cfg.DeviceName,
		ClientName: cfg.ClientName, Label: cfg.Label, PinnedFingerprint: cfg.Fingerprint, InsecureLoopback: cfg.InsecureLoopback,
		Ext: Hello(cfg.Features...), Caps: proto.DefaultCaps(), Zlink: cfg.Zlink})
	if err != nil {
		problem, msg := classify(err)
		l.mu.Lock()
		after := l.setStateLocked(StateUnreachable, problem, msg)
		l.scheduleLocked(problem)
		l.mu.Unlock()
		after()
		return err
	}
	w, _ := ParseWelcome(c.WelcomeExt())
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		_ = c.Close()
		return wire.ErrClosed
	}
	l.cfg.PairCode = "" // single use: forgotten once it worked
	fp := c.ServerFingerprint()
	if l.cfg.Fingerprint == "" && fp != "" {
		l.cfg.Fingerprint = fp // trust on first use, then pinned for the life of the link
	}
	l.c = c
	l.backoff = 0
	l.agreed = slices.Clone(w.Features)
	clear(l.focus) // a new connection tells it again
	l.info.Fingerprint, l.info.Server, l.info.DeviceID, l.info.HeadID, l.info.Role = l.cfg.Fingerprint, c.ServerName(), c.DeviceID(), w.ID, c.Role()
	l.info.HolderID = c.HolderID()
	l.info.Features = l.agreed
	if l.info.Features == nil {
		l.info.Features = []string{}
	}
	l.order = l.order[:0]
	for _, s := range c.Sessions() {
		l.order = append(l.order, s.ID)
		l.sessions[s.ID] = s
	}
	clear(l.attached)
	clear(l.sent)
	l.mu.Unlock()

	go l.pump(c)
	if cfg.Display != nil && slices.Contains(w.Features, FeatDisplay) {
		d := DisplayOf(*cfg.Display)
		_ = c.RawSend(ctx, TDisplay, fields(d))
	}
	var states []head.Message
	for _, s := range c.Sessions() {
		states = append(states, head.Message{Class: head.State, Session: s.ID, Key: KeySession, Payload: s})
	}
	l.deliver(states...)
	l.worldsReset()
	l.mu.Lock()
	suspended := l.suspended
	l.mu.Unlock()
	if suspended {
		l.mu.Lock()
		after := l.setStateLocked(StateDetached, "", "")
		l.mu.Unlock()
		after()
		return nil
	}
	return l.attachAll(ctx)
}

// attachAll attaches every known session that is not attached yet.
func (l *Link) attachAll(ctx context.Context) error {
	l.mu.Lock()
	c := l.c
	if c == nil {
		l.mu.Unlock()
		return wire.ErrClosed
	}
	var todo []string
	for _, id := range l.order {
		if !l.attached[id] {
			todo = append(todo, id)
			l.attached[id] = true
		}
	}
	since := map[string]*uint64{}
	for _, id := range todo {
		if n, ok := l.last[id]; ok {
			since[id] = &n
		}
	}
	l.mu.Unlock()
	var first error
	for _, id := range todo {
		if err := c.Attach(ctx, id, since[id], l.cfg.MaxBacklog); err != nil && first == nil {
			first = err
		}
		l.resendSize(ctx, c, id)
	}
	l.mu.Lock()
	after := l.setStateLocked(StateAttached, "", "")
	l.mu.Unlock()
	after()
	l.rejoinGPlus()
	return first
}

// Suspend is squatClient's /suspend: every session is detached (the engine keeps them running and
// recording) and the link stays connected so session states still arrive. It returns how many
// sessions were detached.
func (l *Link) Suspend(ctx context.Context) int {
	l.mu.Lock()
	l.suspended = true
	c := l.c
	var ids []string
	for _, id := range l.order {
		if l.attached[id] {
			ids = append(ids, id)
		}
	}
	clear(l.attached)
	after := func() {}
	if c != nil {
		after = l.setStateLocked(StateDetached, "", "")
	} else {
		in := l.infoLocked()
		after = func() {
			if l.cfg.OnState != nil {
				l.cfg.OnState(in)
			}
		}
	}
	var joined []string
	if containsStr(l.agreed, FeatGPlus) {
		for s := range l.joins {
			joined = append(joined, s)
		}
	}
	l.mu.Unlock()
	if c != nil {
		for _, s := range joined { // a suspended display holds nothing of the game's GMCP+
			l.raw(TGPlusLeave, GPlusFrame{Session: s})
		}
		for _, id := range ids {
			_ = c.Detach(ctx, id)
		}
	}
	l.closedGPlus("suspended")
	after()
	return len(ids)
}

// Resume re-attaches every session from the last seq held; what was missed is replayed from the
// engine's ring. A link that is not connected connects again first (Resume is an explicit act).
func (l *Link) Resume(ctx context.Context) error {
	l.mu.Lock()
	l.suspended = false
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return l.Connect(ctx)
	}
	return l.attachAll(ctx)
}

// Close ends the link; the sessions keep running in the engine.
func (l *Link) Close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	c := l.c
	l.c = nil
	if l.retry != nil {
		l.retry.Stop()
		l.retry = nil
	}
	after := l.setStateLocked(StateClosed, "", "")
	l.mu.Unlock()
	close(l.stop)
	if c != nil {
		_ = c.Close()
	}
	after()
}

// scheduleLocked arms an automatic reconnect after a loss (AutoReconnect; never after a refusal
// that a retry cannot fix).
func (l *Link) scheduleLocked(problem string) {
	if !l.cfg.AutoReconnect || l.closed || problem == ProblemFingerprint || problem == ProblemAuth {
		return
	}
	if l.backoff == 0 {
		l.backoff = time.Second
	} else {
		l.backoff = min(2*l.backoff, 30*time.Second)
	}
	if l.retry != nil {
		l.retry.Stop()
	}
	l.retry = time.AfterFunc(l.backoff, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = l.Connect(ctx)
	})
}

// classify turns a dial error into a problem code and a sentence for people.
func classify(err error) (string, string) {
	if errors.Is(err, tlsutil.ErrFingerprintMismatch) {
		return ProblemFingerprint, "the engine's certificate does not match the pinned fingerprint: refusing to connect (pair again if it was replaced on purpose)"
	}
	if pe, ok := errors.AsType[*wire.ProtoError](err); ok {
		switch pe.Code {
		case proto.ErrAuthFailed:
			return ProblemAuth, "the engine refused this device (not paired, revoked, or a wrong pairing code)"
		case proto.ErrRateLimited:
			return ProblemRateLimited, pe.Message
		}
	}
	return ProblemUnreachable, err.Error()
}

// pump reads one connection's events until it ends.
func (l *Link) pump(c *wire.Client) {
	for ev := range c.Events() {
		switch e := ev.(type) {
		case wire.Line:
			l.entry(e.Session, e.Seq, LineOf(e.Line))
		case wire.Gmcp:
			l.entry(e.Session, e.Seq, e.GmcpMsg)
		case wire.Msdp:
			l.entry(e.Session, e.Seq, e.MsdpMsg)
		case wire.Control:
			l.entry(e.Session, e.Seq, ControlEntry{e.ControlRecord})
		case wire.Notice:
			l.deliver(head.Message{Class: head.Ephemeral, Session: e.Session, Key: KeyNotice, Payload: ControlEntry{e.ControlRecord}})
		case wire.Backlog:
			var ms []head.Message
			for _, en := range e.Entries {
				var p any
				switch {
				case en.Line != nil:
					p = LineOf(*en.Line)
				case en.Gmcp != nil:
					p = *en.Gmcp
				case en.Msdp != nil:
					p = *en.Msdp
				case en.Control != nil:
					p = ControlEntry{*en.Control}
				}
				if m, ok := l.entryMsg(e.Session, en.Seq(), p); ok {
					m.Key = KeyReplay // replayed, not live: Local runs it for display effects only
					if ln, ok := m.Payload.(line.Line); ok {
						ln.Replayed = true
						m.Payload = ln
					}
					ms = append(ms, m)
				}
			}
			l.deliver(ms...)
		case wire.Attached:
			if e.Gap != nil {
				l.deliver(head.Message{Class: head.Ephemeral, Session: e.Session, Payload: Gap{Session: e.Session, Missed: e.Gap.Missed}})
			}
		case wire.Lost:
			l.noteLost(e.Session, e.Frame)
		case wire.SessionState:
			l.sessionState(c, e.Info)
		case wire.Removed:
			l.mu.Lock()
			delete(l.sessions, e.Session)
			delete(l.attached, e.Session)
			delete(l.last, e.Session)
			delete(l.joins, e.Session)
			l.order = slices.DeleteFunc(l.order, func(id string) bool { return id == e.Session })
			l.mu.Unlock()
			l.deliver(head.Message{Class: head.State, Session: e.Session, Key: KeyRemoved, Payload: Removed{Session: e.Session}})
		case wire.Ext:
			l.ext(c, e)
		case wire.Closed:
			l.lost(c, e.Err)
			return
		}
	}
	l.lost(c, nil)
}

// entryMsg records seq as delivered and wraps p; ok is false for a session that is not attached
// (a frame in flight across a Suspend: it comes back with the next attach's replay).
func (l *Link) entryMsg(session string, seq uint64, p any) (head.Message, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.attached[session] {
		return head.Message{}, false
	}
	if seq > l.last[session] {
		l.last[session] = seq
	}
	return head.Message{Class: head.Entry, Session: session, Seq: seq, Payload: p}, true
}

func (l *Link) entry(session string, seq uint64, p any) {
	if m, ok := l.entryMsg(session, seq, p); ok {
		l.deliver(m)
	}
}

func (l *Link) sessionState(c *wire.Client, s proto.SessionInfo) {
	l.mu.Lock()
	_, known := l.sessions[s.ID]
	l.sessions[s.ID] = s
	attach := false
	var since *uint64
	if !known {
		l.order = append(l.order, s.ID)
		if l.c == c && !l.suspended {
			attach = true
			l.attached[s.ID] = true
			if n, ok := l.last[s.ID]; ok {
				since = &n
			}
		}
	}
	l.mu.Unlock()
	l.deliver(head.Message{Class: head.State, Session: s.ID, Key: KeySession, Payload: s})
	if attach {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = c.Attach(ctx, s.ID, since, l.cfg.MaxBacklog)
		l.resendSize(ctx, c, s.ID)
		cancel()
	}
}

// ext decodes an ext.head frame into the payload an in-process head is posted.
func (l *Link) ext(c *wire.Client, e wire.Ext) {
	if l.pkgExt(e) || l.worldsExt(e) {
		return
	}
	switch e.T {
	case TModelSnapshot:
		var m ModelSnapshotMsg
		if json.Unmarshal(e.Raw, &m) == nil {
			l.deliver(head.Message{Class: head.Reply, Payload: ui.Snapshot{Trees: m.Trees}})
		}
	case TModelPatch:
		var m ModelPatchMsg
		if json.Unmarshal(e.Raw, &m) == nil {
			l.deliver(head.Message{Class: head.Model, Payload: m.Update})
		}
	case TLayout:
		var m LayoutMsg
		if json.Unmarshal(e.Raw, &m) == nil {
			l.deliver(head.Message{Class: head.State, Session: m.Layout.Session, Key: "layout", Payload: m.Layout})
		}
	case TEvent:
		var m EventMsg
		if json.Unmarshal(e.Raw, &m) != nil {
			return
		}
		var data any
		if len(m.Data) > 0 {
			_ = json.Unmarshal(m.Data, &data)
		}
		cls := head.Ephemeral
		if m.Keep {
			cls = head.State
		}
		l.deliver(head.Message{Class: cls, Session: m.Session, Key: m.Key, Payload: gui.Event{Name: m.Name, Data: data}})
	case TLines:
		var m LinesMsg
		if json.Unmarshal(e.Raw, &m) == nil && len(m.Lines) > 0 {
			l.deliver(head.Message{Class: head.Entry, Payload: m.Lines})
		}
	case TResync:
		l.resync(c)
	case TScripts:
		l.scriptsIn(e.Raw)
	case TLockState, TLockChanged, TLockRequested:
		l.lockIn(e.T, e.Raw)
	case TGPlusOpen, TGPlusMsg, TGPlusClose:
		l.gplusIn(e.T, e.Raw)
	case TDevtoolsRes, TDevtoolsEvt:
		l.devtoolsIn(e.Raw)
	case TPanels:
		var m PanelsMsg
		if json.Unmarshal(e.Raw, &m) == nil && m.Session != "" {
			l.deliver(head.Message{Class: head.State, Session: m.Session, Key: "panels", Payload: m.Panels})
		}
	case TMediaCue:
		var m MediaCueMsg
		if json.Unmarshal(e.Raw, &m) == nil && m.Op != "" {
			if m.Ts > 0 {
				m.At = time.UnixMilli(m.Ts)
			}
			l.deliver(head.Message{Class: head.Cue, Session: m.Session, At: m.At, Payload: m.Cue})
		}
	}
}

// resync answers head.resync: the engine dropped what it had queued for this head and sends
// nothing until it hears head.resynced; then every attached session is attached again from the
// last seq delivered, so the replay from the ring closes the hole without duplicates.
func (l *Link) resync(c *wire.Client) {
	l.mu.Lock()
	var ids []string
	since := map[string]*uint64{}
	for _, id := range l.order {
		if l.attached[id] {
			ids = append(ids, id)
			if n, ok := l.last[id]; ok {
				since[id] = &n
			}
		}
	}
	l.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.RawSend(ctx, TResynced, nil); err != nil {
		return
	}
	l.worldsReset() // a worlds.changed may have been among what the engine dropped
	for _, id := range ids {
		_ = c.Attach(ctx, id, since[id], l.cfg.MaxBacklog)
		l.resendSize(ctx, c, id)
	}
}

// resendSize tells the engine a session's window size again after an attach (a new connection, a resync,
// a session that appeared): a size sent while the link was down or the session not attached yet was lost,
// and the window's layout does not change again by itself to send it. Nothing when none was reported.
func (l *Link) resendSize(ctx context.Context, c *wire.Client, session string) {
	l.mu.Lock()
	sz, ok := l.size[session]
	l.mu.Unlock()
	if ok {
		_ = l.sendSize(ctx, c, session, sz[0], sz[1])
	}
}

// sendSize reports a window size, with the width this display wants the game told when it has a rule.
func (l *Link) sendSize(ctx context.Context, c *wire.Client, session string, cols, rows int) error {
	l.mu.Lock()
	r := l.rule
	l.mu.Unlock()
	if r == nil {
		return c.Resize(ctx, session, cols, rows)
	}
	return c.ResizeNAWS(ctx, session, cols, rows, r.NAWSWidth(cols))
}

// SetNAWSRule gives the link this display's width rule: every size it reports carries the width to tell
// the game, and a change of the rule sends the size again for every attached session.
func (l *Link) SetNAWSRule(r NAWSRule) {
	l.mu.Lock()
	l.rule = r
	l.mu.Unlock()
	r.OnNAWSChange(l.retellSizes)
}

// retellSizes sends each attached session's size again after the rule moved (/wrap N, /set wrapsize,
// /set wrap, /set emulation): not only the session in front.
func (l *Link) retellSizes() {
	l.mu.Lock()
	var ids []string
	for id := range l.attached {
		ids = append(ids, id)
	}
	l.mu.Unlock()
	for _, id := range ids {
		id := id
		l.queue(func(c *wire.Client) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			l.resendSize(ctx, c, id)
		})
	}
}

// lost handles the end of connection c.
// noteLost delivers the lost line for a session: the frame, or the bare 4410 close unless the frame came first.
func (l *Link) noteLost(session string, frame json.RawMessage) {
	l.mu.Lock()
	if l.lostSeen == nil {
		l.lostSeen = map[string]bool{}
	}
	dup := frame == nil && l.lostSeen[session]
	l.lostSeen[session] = frame != nil // a close after its frame adds nothing; the next try starts fresh
	l.mu.Unlock()
	if dup {
		return
	}
	l.deliver(head.Message{Class: head.Ephemeral, Session: session, Key: KeyLost, Payload: Lost{Session: session, Frame: frame}})
}

func (l *Link) lost(c *wire.Client, err error) {
	l.mu.Lock()
	if l.c != c {
		l.mu.Unlock()
		return
	}
	var held []string
	if wire.IsLostClose(err) { // close 4410 with or without the frame before it
		held = slices.Clone(l.order)
	}
	defer func() {
		for _, id := range held {
			l.noteLost(id, nil)
		}
	}()
	l.c = nil
	l.agreed = nil
	l.lockReset()
	clear(l.attached)
	if l.closed {
		l.mu.Unlock()
		return
	}
	msg := "the connection to the engine was lost"
	if err != nil {
		msg += ": " + err.Error()
	}
	after := l.setStateLocked(StateUnreachable, ProblemConnectionLost, msg)
	l.scheduleLocked(ProblemConnectionLost)
	l.mu.Unlock()
	l.closedGPlus("the link to the relay was lost")
	after()
}

// ---- input ----

// writer sends queued input in order, off the caller's goroutine.
func (l *Link) writer() {
	for {
		select {
		case <-l.stop:
			return
		case f := <-l.inq:
			l.mu.Lock()
			c := l.c
			l.mu.Unlock()
			if c != nil {
				f(c)
			}
		}
	}
}

func (l *Link) queue(f func(c *wire.Client)) {
	select {
	case l.inq <- f:
	case <-l.stop:
	default:
		l.note("", "input dropped: the engine is not keeping up")
	}
}

// note shows one line to this head only.
func (l *Link) note(session, text string) {
	l.deliver(head.Message{Class: head.Ephemeral, Session: session,
		Payload: line.Line{Session: session, Origin: line.Script, Time: l.cfg.Now(), Spans: []line.Span{{Text: "% " + text}}}})
}

func (l *Link) raw(t string, v any) {
	l.queue(func(c *wire.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.RawSend(ctx, t, fields(v))
	})
}

// fields turns a frame struct into RawSend's map (v and t are set by RawSend).
func fields(v any) map[string]any {
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	delete(m, "v")
	delete(m, "t")
	return m
}

// usable says why input cannot go out now ("" when it can).
func (l *Link) usable(session string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.c == nil:
		return "not connected to the engine: resume or reconnect first"
	case session != "" && l.suspended:
		return "detached from the engine (suspended): resume first"
	case l.info.Role == wire.RoleViewer:
		return "this device is paired as a viewer: it can read but not type"
	}
	return ""
}

// SendLine sends a typed line to a session (the engine echoes it to every head).
func (l *Link) SendLine(session, text string) {
	if why := l.usable(session); why != "" {
		l.note(session, why)
		return
	}
	l.queue(func(c *wire.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.Send(ctx, session, text); err != nil {
			l.note(session, "not sent: "+err.Error())
		}
	})
}

// SendSecret sends a line the engine must not record, echo or log (a password). It is refused
// when the engine cannot promise that.
func (l *Link) SendSecret(session, text string) {
	if why := l.usable(session); why != "" {
		l.note(session, why)
		return
	}
	l.queue(func(c *wire.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.SendSecret(ctx, session, text); err != nil {
			l.note(session, "not sent: "+err.Error())
		}
	})
}

// SendGMCP sends a GMCP message to a session's game (a script's sendGMCP): data is the message's
// JSON ("" for none). It fails at once when input cannot go out or data is not JSON; the send
// itself is queued like a line.
func (l *Link) SendGMCP(session, pkg, data string) error {
	if why := l.usable(session); why != "" {
		return errors.New(why)
	}
	var v any
	if data = strings.TrimSpace(data); data != "" {
		if !json.Valid([]byte(data)) {
			return fmt.Errorf("GMCP %s: the data is not JSON", pkg)
		}
		v = json.RawMessage(data)
	}
	l.queue(func(c *wire.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.SendGmcp(ctx, session, pkg, v); err != nil {
			l.note(session, "GMCP not sent: "+err.Error())
		}
	})
	return nil
}

// Input sends a head's input: a front end's head.Head can take Link.Input as its input function
// (gui.Options.Input), so it drives a remote session exactly as a local one.
func (l *Link) Input(in head.Input) {
	switch in.Kind {
	case head.Line:
		l.SendLine(in.Session, in.Text)
	case head.Key:
		if l.Has(FeatKeys) {
			l.raw(TKey, KeyMsg{Session: in.Session, Key: in.Key})
		}
	case head.Click:
		if a, ok := in.Data.(gui.Activation); ok && l.Has(FeatAct) {
			l.raw(TAct, ActMsg{Session: in.Session, Activation: a})
		}
	case head.WorkspaceCmd:
		if c, ok := in.Data.(gui.Command); ok && l.Has(FeatAct) {
			l.raw(TCmd, CmdMsg{Session: in.Session, Name: c.Name, Args: c.Args})
		}
	case head.Telnet:
		if local, ok := in.Data.(bool); ok && l.Has(FeatTelnet) {
			l.raw(TTelnetEcho, TelnetEchoMsg{Session: in.Session, Local: local})
		}
	case head.Focus:
		if l.Has(FeatView) {
			l.raw(TView, ViewMsg{Session: in.Session})
		}
	case head.Window:
		if op, ok := in.Data.(head.WindowOp); ok && l.Has(FeatWM) {
			if t, f := windowFrame(in.Session, op); t != "" {
				l.raw(t, f)
			}
		}
	case head.Resize, head.Caps:
		if in.Caps == nil {
			return
		}
		caps := *in.Caps
		l.mu.Lock()
		l.cfg.Display = &caps
		if in.Kind == head.Resize && in.Session != "" {
			if l.size == nil {
				l.size = map[string][2]int{}
			}
			l.size[in.Session] = [2]int{caps.Cols, caps.Rows}
		}
		l.mu.Unlock()
		if l.Has(FeatDisplay) {
			l.raw(TDisplay, DisplayOf(caps))
		}
		if in.Kind == head.Resize && in.Session != "" {
			session, cols, rows := in.Session, caps.Cols, caps.Rows
			l.queue(func(c *wire.Client) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = l.sendSize(ctx, c, session, cols, rows)
			})
		}
	}
}

// ModelGet asks for a fresh snapshot (a head whose copy of a tree fell out of step).
func (l *Link) ModelGet() {
	if l.Has(FeatModel) {
		l.raw(TModelGet, struct{}{})
	}
}

// OpenWorld asks the engine to connect a world (it becomes a session every head sees).
func (l *Link) OpenWorld(ctx context.Context, w proto.World) (proto.SessionInfo, error) {
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return proto.SessionInfo{}, wire.ErrClosed
	}
	return c.Connect(ctx, w)
}

// CloseWorld asks the engine to disconnect a session's game connection.
func (l *Link) CloseWorld(ctx context.Context, session string) error {
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return wire.ErrClosed
	}
	return c.Disconnect(ctx, session)
}

// Dismiss asks the engine to forget an ended session for good (SWP session.dismiss; it refuses a
// live one). Every head hears of it as Removed.
func (l *Link) Dismiss(ctx context.Context, session string) error {
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return wire.ErrClosed
	}
	return c.Dismiss(ctx, session)
}

// Ack tells the engine how far this device has read a session, so what it counts unread for the
// device at the next attach is only what came after.
func (l *Link) Ack(ctx context.Context, session string, seq uint64) error {
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return wire.ErrClosed
	}
	return c.Ack(ctx, session, seq)
}

// URLFor is the SWP endpoint for host[:port]: the port defaults to proto.DefaultTFPort and the path
// to EnginePath (wpmu's squatter). Loopback hosts may use plain ws:// when insecure is set.
func URLFor(hostport string, insecure bool) (string, error) {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return "", errors.New("no host given")
	}
	if strings.Contains(hostport, "://") {
		return hostport, nil
	}
	if !strings.Contains(strings.TrimPrefix(strings.TrimSuffix(hostport, "]"), "["), ":") || strings.HasSuffix(hostport, "]") {
		hostport = fmt.Sprintf("%s:%d", hostport, proto.DefaultTFPort)
	}
	scheme := "wss"
	if insecure {
		scheme = "ws"
	}
	return scheme + "://" + hostport + EnginePath, nil
}

// EnginePath is where an engine (wpmu, kind tf-squatterd) serves SWP; a URL without a path gets it.
const EnginePath = "/tfsp"

// withPath gives a URL without a path the engine's.
func withPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Path != "" && u.Path != "/") {
		return raw
	}
	u.Path = EnginePath
	return u.String()
}

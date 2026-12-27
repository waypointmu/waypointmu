// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync/atomic"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// ID names a session for its lifetime.
type ID string

// State is where a session is in its life.
type State int

const (
	Connecting State = iota
	Connected
	Closing
	Closed
)

func (s State) String() string {
	switch s {
	case Connecting:
		return "connecting"
	case Connected:
		return "connected"
	case Closing:
		return "closing"
	}
	return "closed"
}

// Conn is what a session needs from a connection; *net.Conn satisfies it.
type Conn interface {
	EventSource
	SendLine(text string) error
	Write(text string) error
	SendProto(proto, name string, value any) error
	RequestEcho(local bool)
	Resize(cols, rows int)
	Close() error
}

var _ Conn = (*net.Conn)(nil)

// DialFunc opens a connection to a world. It runs on a network worker, never on the loop.
type DialFunc func(ctx context.Context, world string) (Conn, error)

// Options configure a Manager.
type Options struct {
	// InboxCap is how many connection events wait for the loop before the reader stops (default 512).
	InboxCap int
	// SendQueueCap is how many writes wait before the session is closed as stuck (default 1024).
	SendQueueCap int
	// OnEvent receives each connection event, on the loop, in order. net.Closed is delivered once,
	// after the state has become Closed.
	OnEvent func(s *Session, ev net.Event)
	// OnState receives each state change, on the loop, with a reason for Closing and Closed.
	OnState func(s *Session, st State, reason string)
	// OnOpen, when set, is called on the loop once a session's connection is up (after OnState's
	// Connected): the world's runtimes start here (the package manager's Attach). It runs for
	// every open, with or without GMCP.
	OnOpen func(s *Session)
	// GMCP, when set, is the engine's GMCP layer: incoming GMCP goes through it (merge, events)
	// before OnEvent sees the message, the option turning on sends Core.Hello and Core.Supports.Set
	// through it, and the Manager becomes its Sender. Sessions are keyed by session ID.
	GMCP *gmcp.State
	// GNext configures the GNext protocol client that runs on GMCP (gmcp/gnext). It is used only
	// when GMCP is set.
	GNext gnext.Options
}

// gnextTick is how often the loop drives the GNext timers (resyncs and command timeouts).
const gnextTick = 250 * time.Millisecond

// Manager owns every session. It is loop-owned: call its methods on the loop.
type Manager struct {
	l    *core.Loop
	dial DialFunc
	o    Options
	done chan struct{}

	seq     int
	byID    map[ID]*Session
	byWorld map[string]*Session
	order   []*Session
	fg      *Session
	closed  bool
	nextSrc atomic.Uint32

	gnext     *GNext // one per GMCP state; nil without GMCP
	gnextTick core.TimerID
	wanted    map[string]map[string]gnext.SubReq // by world: the GNext packages the client asked for
}

// NewManager returns a manager whose sessions dial with dial.
func NewManager(l *core.Loop, dial DialFunc, o Options) *Manager {
	if o.InboxCap <= 0 {
		o.InboxCap = 512
	}
	if o.SendQueueCap <= 0 {
		o.SendQueueCap = 1024
	}
	m := &Manager{l: l, dial: dial, o: o, done: make(chan struct{}), byID: map[ID]*Session{}, byWorld: map[string]*Session{},
		wanted: map[string]map[string]gnext.SubReq{}}
	m.nextSrc.Store(1 << 20) // away from the small source numbers callers use
	if o.GMCP != nil {
		o.GMCP.SetSender(m)
		m.gnext = &GNext{Client: gnext.New(o.GMCP, o.GNext), m: m}
		m.gnextTick = l.Every(gnextTick, m.gnext.Tick)
	}
	return m
}

// GNext returns the GNext client of the manager's GMCP layer, or nil when the manager has no GMCP.
// Its Subscribe and Unsubscribe record the wanted set of the session's world (gnext.go).
func (m *Manager) GNext() *GNext { return m.gnext }

// ErrExists is returned by Connect when the world already has a live session.
var ErrExists = errors.New("session: world already connected")

// Connect starts a connection to world and returns at once; the session is Connecting until the
// dial finishes on a network worker (then Connected, or Closed with the dial error as reason).
func (m *Manager) Connect(world string) (*Session, error) {
	if m.closed {
		return nil, errors.New("session: manager closed")
	}
	old := m.byWorld[world]
	if old != nil && old.state < Closing {
		return nil, ErrExists
	}
	m.seq++
	s := &Session{m: m, id: ID(fmt.Sprintf("s%d", m.seq)), world: world, src: core.Source(m.nextSrc.Add(1))}
	if old != nil {
		s.charset = old.charset // a charset chosen before (offline, or last time) carries over
	}
	m.byID[s.id] = s
	m.byWorld[world] = s
	m.order = append(m.order, s)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	core.Detached(m.l, s.src, func(context.Context) (Conn, error) { return m.dial(ctx, world) }, func(c Conn, err error) {
		cancel()
		if err != nil {
			s.end("connect failed: " + err.Error())
			return
		}
		if s.state != Connecting { // disconnected while dialling
			c.Close()
			return
		}
		s.attach(c)
	})
	return s, nil
}

// Adopt makes an already open connection a session (a /restart child, a test). Call it on the loop.
func (m *Manager) Adopt(world string, c Conn) (*Session, error) {
	if old := m.byWorld[world]; old != nil && old.state < Closing {
		return nil, ErrExists
	}
	m.seq++
	s := &Session{m: m, id: ID(fmt.Sprintf("s%d", m.seq)), world: world, src: core.Source(m.nextSrc.Add(1)), state: Connecting}
	m.byID[s.id] = s
	m.byWorld[world] = s
	m.order = append(m.order, s)
	s.attach(c)
	return s, nil
}

func (m *Manager) Get(id ID) (*Session, bool) { s, ok := m.byID[id]; return s, ok }

// ByWorld returns the world's most recent session (live or closed).
func (m *Manager) ByWorld(name string) (*Session, bool) { s, ok := m.byWorld[name]; return s, ok }

// List returns the sessions in the order they were opened.
func (m *Manager) List() []*Session { return append([]*Session(nil), m.order...) }

// Worlds lists the worlds that have a session, sorted.
func (m *Manager) Worlds() []string {
	w := make([]string, 0, len(m.byWorld))
	for k := range m.byWorld {
		w = append(w, k)
	}
	sort.Strings(w)
	return w
}

func (m *Manager) Foreground() *Session { return m.fg }

func (m *Manager) SetForeground(id ID) error {
	if id == "" {
		m.fg = nil
		return nil
	}
	s, ok := m.byID[id]
	if !ok {
		return fmt.Errorf("session: no session %s", id)
	}
	m.fg = s
	return nil
}

// Rename moves world's sessions to newName (the world was renamed while connected): the
// connection, its state and its ID stay; World() reports the new name from now on. It fails when
// newName has a live session of its own. Call it on the loop.
func (m *Manager) Rename(world, newName string) error {
	if world == newName {
		return nil
	}
	if o := m.byWorld[newName]; o != nil && o.state < Closing {
		return ErrExists
	}
	delete(m.byWorld, newName)
	if set, ok := m.wanted[world]; ok { // the GNext wanted set follows the world
		delete(m.wanted, world)
		m.wanted[newName] = set
	}
	for _, s := range m.order {
		if s.world == world {
			s.world = newName
		}
	}
	if s, ok := m.byWorld[world]; ok {
		delete(m.byWorld, world)
		m.byWorld[newName] = s
	}
	return nil
}

// Forget removes a closed session from the lists.
func (m *Manager) Forget(id ID) {
	s, ok := m.byID[id]
	if !ok || s.state != Closed {
		return
	}
	delete(m.byID, id)
	if m.gnext != nil {
		m.gnext.Detach(string(id)) // a no-op when the session already ended
	}
	if m.o.GMCP != nil {
		m.o.GMCP.Drop(string(id))
	}
	if m.byWorld[s.world] == s {
		delete(m.byWorld, s.world)
	}
	for i, x := range m.order {
		if x == s {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	if m.fg == s {
		m.fg = nil
	}
}

// Close disconnects every session and stops their goroutines. Call it on the loop.
func (m *Manager) Close() {
	if m.closed {
		return
	}
	m.closed = true
	if m.gnext != nil {
		m.l.Stop(m.gnextTick)
	}
	for _, s := range m.order {
		s.Disconnect("client closed")
	}
	close(m.done)
}

// Session is one game connection. Loop-owned.
type Session struct {
	m      *Manager
	id     ID
	world  string
	src    core.Source
	state  State
	reason string
	conn   Conn
	pump   *Pump
	w      *Writer
	cancel context.CancelFunc

	welcomed bool          // the GNext welcome of this session has been seen (restoreGNext)
	charset  string        // chosen with SetCharset (kept for the next connection)
	loop     *net.Loopback // what Feed parses with while offline
	capt     *Capturer     // quiet reads (capture.go), made on first use
}

// Captures is the session's capture machinery: its line pipeline calls Offer for every complete
// game line before triggers, display and history. Call it on the loop.
func (s *Session) Captures() *Capturer {
	if s.capt == nil {
		s.capt = NewCapturer(CapturerOptions{
			Send: s.Send,
			After: func(d time.Duration, fn func()) func() {
				id := s.m.l.After(d, fn)
				return func() { s.m.l.Stop(id) }
			},
		})
		if s.state == Closed {
			s.capt.End()
		}
	}
	return s.capt
}

// Capture runs cmds as a quiet read (capture.go) and calls done on the loop with the lines between
// the markers. The caller checks perm "session:capture" for any principal other than the user.
func (s *Session) Capture(cmds []string, o CaptureOptions, done func([]line.Line, error)) {
	if s.state != Connected {
		done(nil, ErrNotConnected)
		return
	}
	s.Captures().Capture(cmds, o, done)
}

// SetCaptureMarker sets the marker template for a game type that has no think ("" the default).
func (s *Session) SetCaptureMarker(template string) error { return s.Captures().SetMarker(template) }

func (s *Session) ID() ID              { return s.id }
func (s *Session) World() string       { return s.world }
func (s *Session) State() State        { return s.state }
func (s *Session) Reason() string      { return s.reason }
func (s *Session) Source() core.Source { return s.src }

// Conn is the open connection (nil before Connected and after Closed).
func (s *Session) Conn() Conn { return s.conn }

// Pump is the connection's reader pump (nil before Connected).
func (s *Session) Pump() *Pump { return s.pump }

func (s *Session) setState(st State, reason string) {
	s.state, s.reason = st, reason
	if s.m.o.OnState != nil {
		s.m.o.OnState(s, st, reason)
	}
}

func (s *Session) attach(c Conn) {
	s.conn = c
	if gn := s.m.gnext; gn != nil {
		// Refusals by the server leave the wanted set (gnext.go); the listener ends with the session state.
		gn.OnSubscribed(string(s.id), func(subs []gnext.SubEntry) { s.m.forgetRefused(s.world, subs) })
	}
	if cc, ok := c.(charsetConn); ok && s.charset != "" {
		_ = cc.SetCharset(s.charset) // the charset chosen while offline carries over
	}
	s.w = NewWriter(s.m.o.SendQueueCap, func(err error) {
		s.m.l.Post(s.src, func() { s.Disconnect("write failed: " + err.Error()) })
	})
	s.setState(Connected, "")
	s.pump = StartPump(s.m.l, s.src, c, s.m.o.InboxCap, s.deliver, s.m.done)
	if s.m.o.OnOpen != nil {
		s.m.o.OnOpen(s)
	}
}

func (s *Session) deliver(batch []net.Event) {
	for _, ev := range batch {
		if cl, ok := ev.(net.Closed); ok {
			reason := "remote closed"
			if cl.Err != nil {
				reason += ": " + cl.Err.Error()
			}
			if s.state < Closed {
				s.end(reason)
			}
			if g := s.m.o.GMCP; g != nil {
				g.Disable(string(s.id))
				if s.m.gnext != nil {
					s.m.gnext.Detach(string(s.id)) // the session ends: its GNext state goes with it
				}
			}
			if s.m.o.OnEvent != nil {
				s.m.o.OnEvent(s, ev)
			}
			continue
		}
		if s.state == Closed {
			continue // events after a local disconnect
		}
		s.gmcpEvent(ev)
		if s.m.o.OnEvent != nil {
			s.m.o.OnEvent(s, ev)
		}
	}
}

// gmcpEvent feeds the GMCP layer: the option turning on or off, and every received message.
func (s *Session) gmcpEvent(ev net.Event) {
	g := s.m.o.GMCP
	if g == nil {
		return
	}
	id := string(s.id)
	switch e := ev.(type) {
	case net.OptionChange:
		if e.Opt != telnet.OptGMCP || e.Side != telnet.Them {
			return
		}
		if e.On {
			if gn := s.m.gnext; gn != nil {
				// Attach before Enable, so the first Core.Supports.Set carries the GNext features.
				// It fails only on a bad presentation class (a configuration fault) or a GNext.*
				// claim the session already holds, neither of which a connection can recover from.
				_ = gn.Attach(id)
			}
			_ = g.Enable(id)
		} else {
			if gn := s.m.gnext; gn != nil {
				gn.Reset(id) // GMCP off: the subscriptions end, the session stays attached
			}
			g.Disable(id)
		}
	case net.Message:
		if e.Proto != "gmcp" {
			return
		}
		p := e.Name
		if e.Raw != "" {
			p += " " + e.Raw
		}
		_, _ = g.Feed(id, []byte(p)) // a body that does not decode keeps the old value
		s.restoreGNext()
	}
}

// SendGMCP implements gmcp.Sender: one payload ("Package.Name data") to the session with that ID.
func (m *Manager) SendGMCP(session string, payload []byte) error {
	s, ok := m.byID[ID(session)]
	if !ok {
		return ErrNotConnected
	}
	name, data := gmcp.Split(payload)
	var v any
	if len(data) > 0 {
		v = string(data) // valid JSON text is sent verbatim by the telnet layer
	}
	return s.SendProto("gmcp", name, v)
}

// ErrNotConnected is returned by the send methods when the session is not Connected.
var ErrNotConnected = errors.New("session: not connected")

// queue sends through the writer; a full queue closes the session (the game stopped reading).
func (s *Session) queue(write func() error) error {
	if s.state != Connected || s.w == nil {
		return ErrNotConnected
	}
	if err := s.w.Do(write); err != nil {
		if errors.Is(err, ErrQueueFull) {
			s.Disconnect("send queue full: the game is not reading")
		}
		return err
	}
	return nil
}

// Send sends text and a line end. It returns at once; the write happens on the writer goroutine.
func (s *Session) Send(text string) error {
	c := s.conn
	return s.queue(func() error { return c.SendLine(text) })
}

// Write sends text with no line end.
func (s *Session) Write(text string) error {
	c := s.conn
	return s.queue(func() error { return c.Write(text) })
}

// SendProto sends structured data through a protocol handler ("gmcp", "msdp").
func (s *Session) SendProto(proto, name string, value any) error {
	c := s.conn
	return s.queue(func() error { return c.SendProto(proto, name, value) })
}

// RequestEcho is /localecho: local=true sends IAC DONT ECHO, false IAC DO ECHO, in order with text.
func (s *Session) RequestEcho(local bool) error {
	c := s.conn
	return s.queue(func() error { c.RequestEcho(local); return nil })
}

// Resize reports a new window size (NAWS), in order with text.
func (s *Session) Resize(cols, rows int) error {
	c := s.conn
	return s.queue(func() error { c.Resize(cols, rows); return nil })
}

// Flush waits until every write queued so far has reached the connection (before a hand-over).
func (s *Session) Flush(ctx context.Context) error {
	if s.w == nil {
		return nil
	}
	return s.w.Flush(ctx)
}

// Disconnect closes the connection; the session becomes Closed with reason.
func (s *Session) Disconnect(reason string) error {
	if s.state >= Closing {
		return nil
	}
	if s.state == Connecting {
		if s.cancel != nil {
			s.cancel()
		}
		s.end(reason)
		return nil
	}
	s.setState(Closing, reason)
	s.end(reason)
	return nil
}

func (s *Session) end(reason string) {
	if s.state == Closed {
		return
	}
	if s.w != nil {
		w := s.w
		go w.Close() // queued writes still run; never wait on the loop
	}
	if s.conn != nil {
		s.conn.Close()
	}
	s.setState(Closed, reason)
	if s.capt != nil {
		s.capt.End()
	}
}

// SendMSDP sends one MSDP variable to the session with that ID (gmcp.MSDPSender). It answers
// gmcp.ErrMSDPNotAvailable at once when the game has not negotiated MSDP, rather than queueing a
// send that would fail on the writer.
func (m *Manager) SendMSDP(session, name string, value any) error {
	s, ok := m.byID[ID(session)]
	if !ok {
		return ErrNotConnected
	}
	if !msdpReady(s.conn) {
		return gmcp.ErrMSDPNotAvailable
	}
	return s.SendProto("msdp", name, value)
}

// msdpNegotiator is what a real connection (net.Conn) answers about MSDP. A connection without it
// (a test fake) has no MSDP to send to.
type msdpNegotiator interface {
	HasProto(proto string) bool
	Enabled(opt byte, side telnet.Side) bool
}

// msdpReady reports whether the connection has the MSDP handler and the game has negotiated it.
func msdpReady(c Conn) bool {
	n, ok := c.(msdpNegotiator)
	return ok && n.HasProto("msdp") && n.Enabled(telnet.OptMSDP, telnet.Them)
}

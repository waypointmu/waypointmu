// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/waypointmu/waypointmu/net/telnet"

	// Every protocol extension registers itself; adding one is one new
	// package under internal/net/proto plus one line here.
	_ "github.com/waypointmu/waypointmu/net/proto/charset"
	_ "github.com/waypointmu/waypointmu/net/proto/eor"
	_ "github.com/waypointmu/waypointmu/net/proto/gmcp"
	_ "github.com/waypointmu/waypointmu/net/proto/mccp2"
	_ "github.com/waypointmu/waypointmu/net/proto/msdp"
	_ "github.com/waypointmu/waypointmu/net/proto/mssp"
	_ "github.com/waypointmu/waypointmu/net/proto/mxp"
	_ "github.com/waypointmu/waypointmu/net/proto/naws"
	_ "github.com/waypointmu/waypointmu/net/proto/newenv"
	_ "github.com/waypointmu/waypointmu/net/proto/sga"
	_ "github.com/waypointmu/waypointmu/net/proto/ttype"
)

// Event types a Conn yields (aliases of the telnet layer's).
type (
	Event        = telnet.Event
	Text         = telnet.Text
	Prompt       = telnet.Prompt
	Subneg       = telnet.Subneg
	OptionChange = telnet.OptionChange
	Message      = telnet.Message
)

// Closed is the last event of a Conn.
type Closed struct{ Err error }

// Paused is yielded once after Pause has stopped the reader: every event
// before it has been delivered, so a consumer that has seen it knows nothing
// is left in flight.
type Paused struct{}

// Options configure Dial / NewConn.
type Options struct {
	Env      *telnet.Env
	Handlers []telnet.Handler // nil = all registered
	// Without drops the registered handlers for these options when Handlers is nil, so the
	// options are refused (e.g. telnet.OptMXP for mxp=off).
	Without []byte
	// Raw disables the telnet layer (plain byte stream, no negotiation).
	Raw bool
	// Tap, when set, observes the connection's bytes for developer tools (telnet.Tap).
	Tap telnet.Tap
}

// Conn is one server connection: transport + telnet machine + charset.
type Conn struct {
	first  []byte // read before the reader started (Heard)
	rwc    io.ReadWriteCloser
	m      *telnet.Machine
	env    *telnet.Env
	events chan Event
	raw    bool

	flips  int          // how often detection changed its mind (detect.go)
	dec    *TextDecoder // the text decoder for the charset in force (reader goroutine, or Loopback.Feed)
	sink   func(Event)  // where events go: the channel, or a Loopback's callback
	byLine bool         // Text is handed over a line at a time (Loopback)

	runMu   sync.Mutex    // guards running, exited and started
	running bool          // the reader goroutine is alive
	exited  chan struct{} // closed when the reader goroutine returns
	started bool          // the initial negotiation offers have been sent
	pausing atomic.Bool   // Pause asked the reader to stop
	closing atomic.Bool

	// network latency (Mudlet's networkLatencyTime): sentAt is when the write being timed was made
	// (UnixNano, 0 when none is), latency the last measured reply time in ns
	sentAt  atomic.Int64
	latency atomic.Int64

	closeOnce sync.Once
	wmu       sync.Mutex
}

// NewConn wraps an established stream and starts reading. Events arrive on
// Events(); the final one is Closed.
func NewConn(rwc io.ReadWriteCloser, o Options) *Conn {
	c := newConn(rwc, o)
	c.start()
	return c
}

func newConn(rwc io.ReadWriteCloser, o Options) *Conn {
	env := o.Env
	if env == nil {
		env = telnet.NewEnv()
	}
	c := &Conn{rwc: rwc, env: env, events: make(chan Event, 256), raw: o.Raw}
	c.sink = func(e Event) { c.events <- e }
	c.m = telnet.NewMachine(rwc, env, handlers(o))
	if o.Tap != nil {
		c.m.SetTap(o.Tap)
	}
	return c
}

// handlers is o.Handlers, or every registered handler minus o.Without.
func handlers(o Options) []telnet.Handler {
	if o.Handlers != nil || len(o.Without) == 0 {
		return o.Handlers
	}
	all := telnet.NewHandlers()
	out := all[:0]
	for _, h := range all {
		if !slices.Contains(o.Without, h.Option()) {
			out = append(out, h)
		}
	}
	return out
}

// start launches the reader goroutine.
func (c *Conn) start() {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.running {
		return
	}
	c.running = true
	c.pausing.Store(false)
	c.exited = make(chan struct{})
	go c.run(c.exited)
}

// Dial opens a transport and returns a Conn.
func Dial(ctx context.Context, t Transport, host, port string, o Options) (*Conn, error) {
	nc, err := t.Dial(ctx, host, port)
	if err != nil {
		return nil, err
	}
	name := t.Name()
	var heard []byte
	if h, ok := nc.(Heard); ok { // the transport has already read from it: go on with its connection
		nc, heard, name = h.Heard()
	}
	if name == "tls" {
		if o.Env == nil {
			o.Env = telnet.NewEnv()
		}
		o.Env.Do(func(e *telnet.EnvInfo) { e.TLS = true })
	}
	c := newConn(nc, o)
	c.first = heard
	c.start()
	return c, nil
}

// Heard is a connection a transport has already read from while finding out what it is: the connection itself,
// what was read, and the transport's name for it.
type Heard interface {
	net.Conn
	Heard() (net.Conn, []byte, string)
}

// Events is the stream of typed events.
func (c *Conn) Events() <-chan Event { return c.events }

// Env returns the shared terminal environment.
func (c *Conn) Env() *telnet.Env { return c.env }

func (c *Conn) emit(e telnet.Event) {
	if t, ok := e.(telnet.Text); ok && c.byLine {
		// one event per line, each decoded when it is handed over: a handler that changes the
		// charset on a line changes how the rest of the read decodes (Loopback)
		data := t.Data
		for len(data) > 0 {
			n := bytes.IndexByte(data, '\n') + 1
			if n == 0 {
				n = len(data)
			}
			if out := c.decodeText(data[:n]); len(out) > 0 {
				c.sink(telnet.Text{Data: out})
			}
			data = data[n:]
		}
		return
	}
	if t, ok := e.(telnet.Text); ok {
		out := c.decodeText(t.Data)
		if len(out) == 0 {
			return
		}
		e = telnet.Text{Data: out}
	} else if _, ok := e.(telnet.Prompt); ok && c.dec != nil && c.dec.Pending() {
		// GA/EOR ends the prompt: a character it cuts short cannot be finished by what follows
		c.sink(telnet.Text{Data: c.dec.Flush()})
	}
	c.sink(e)
}

// decodeText decodes text with the charset in force now. When the charset has changed since the
// last text, a character the old one left incomplete is ended as U+FFFD first: its bytes are
// never paired with bytes in the new charset.
func (c *Conn) decodeText(data []byte) []byte {
	c.detectCharset(data)
	var pre []byte
	if cs := EnvCharset(c.env); c.dec == nil || c.dec.cs != cs {
		if c.dec != nil {
			pre = c.dec.Flush()
		}
		c.dec = cs.NewDecoder()
	}
	c.dec.Latin1Fallback = !c.env.Snapshot().StrictCharset
	out := c.dec.Decode(data)
	if len(pre) > 0 {
		out = append(pre, out...)
	}
	return out
}

// pendingText is the incomplete character the decoder holds (a handoff carries it over).
func (c *Conn) pendingText() []byte {
	if c.dec == nil {
		return nil
	}
	return append([]byte(nil), c.dec.carry...)
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (c *Conn) run(exited chan struct{}) {
	var err error
	if !c.raw {
		c.runMu.Lock()
		first := !c.started
		c.started = true
		c.runMu.Unlock()
		if first {
			c.m.Start()
		}
	}
	buf := make([]byte, 32768)
	marker, _ := c.rwc.(Marker)
	replaying, state := false, false
	for {
		var n int
		var rerr error
		if len(c.first) > 0 { // read by the transport, before this reader
			n = copy(buf, c.first)
			c.first = c.first[n:]
		} else {
			n, rerr = c.rwc.Read(buf)
		}
		var mark Mark
		if marker != nil {
			// the mark is of the bytes just read: it goes before them when it changes what they are
			mark = marker.Mark()
			if mark.Replay && (!replaying || mark.State != state) || mark.Gap {
				replaying, state = mark.Replay, mark.State
				c.sink(Mark{Replay: mark.Replay, State: mark.State, Gap: mark.Gap})
			}
		}
		if n > 0 {
			if at := c.sentAt.Swap(0); at != 0 {
				c.latency.Store(time.Now().UnixNano() - at)
			}
			if c.raw {
				c.emit(telnet.Text{Data: append([]byte(nil), buf[:n]...)})
			} else if ferr := c.m.Feed(buf[:n], c.emit); ferr != nil {
				err = ferr
				break
			}
		}
		// where the game's stream stands once what was just read is handled, and the end of a replay
		if on := mark.Replay && !mark.Done; mark.Pos != nil || replaying && !on {
			replaying = on
			c.sink(Mark{Replay: on, State: mark.State && on, Pos: mark.Pos})
		}
		if rerr != nil {
			err = rerr
			break
		}
	}
	if c.pausing.Load() && isTimeout(err) {
		// Pause: the reader stops without ending the connection
		c.runMu.Lock()
		c.running = false
		c.runMu.Unlock()
		c.events <- Paused{}
		close(exited)
		return
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	c.runMu.Lock()
	c.running = false
	c.runMu.Unlock()
	c.events <- Closed{Err: err}
	close(c.events)
	c.closing.Store(true)
	c.rwc.Close()
	close(exited)
}

// SendLine sends text followed by CR LF (charset-encoded, IAC-escaped).
func (c *Conn) SendLine(s string) error {
	return c.Write(s + "\r\n")
}

// Write sends text unmodified except for charset encoding and IAC escaping.
func (c *Conn) Write(s string) error {
	b := c.charset().EncodeLossy(s)
	c.sentAt.CompareAndSwap(0, time.Now().UnixNano()) // time the reply (Latency)
	if c.raw {
		_, err := c.rwc.Write(b)
		return err
	}
	return c.m.WriteData(b)
}

// Resize records a new window size and informs the server if NAWS is on.
func (c *Conn) Resize(cols, rows int) {
	c.env.Do(func(e *telnet.EnvInfo) { e.Cols, e.Rows = cols, rows })
	if c.raw {
		return
	}
	for _, name := range []string{"naws"} {
		if h := c.m.HandlerByName(name); h != nil {
			if r, ok := h.(interface {
				Resize(*telnet.Session, int, int)
			}); ok {
				r.Resize(c.m.Session(), cols, rows)
			}
		}
	}
}

// SetScreenReader records whether the player uses a screen reader (MTTS bit 64): new TTYPE and NEW-ENVIRON
// answers carry it, and a game that negotiated NEW-ENVIRON is told of the change (INFO). It reports whether
// the value changed.
func (c *Conn) SetScreenReader(on bool) bool {
	changed := false
	c.env.Do(func(e *telnet.EnvInfo) { changed = e.ScreenReader != on; e.ScreenReader = on })
	if !changed || c.raw {
		return changed
	}
	if h := c.m.HandlerByName("new-environ"); h != nil {
		if r, ok := h.(interface {
			EnvChanged(*telnet.Session, ...string)
		}); ok {
			r.EnvChanged(c.m.Session(), "MTTS")
		}
	}
	return changed
}

// HasProto reports whether the named protocol handler ("gmcp", "msdp") is available for sending,
// so a caller that queues SendProto on a writer can still answer "not available" at once.
func (c *Conn) HasProto(proto string) bool {
	if c.raw {
		return false
	}
	_, ok := c.m.HandlerByName(proto).(telnet.Sender)
	return ok
}

// SendProto sends structured data through the named protocol handler
// ("gmcp", "msdp").
func (c *Conn) SendProto(proto, name string, value any) error {
	h := c.m.HandlerByName(proto)
	s, ok := h.(telnet.Sender)
	if !ok {
		return errors.New(proto + ": protocol not available")
	}
	return s.Send(c.m.Session(), name, value)
}

// RequestEcho is TinyFugue's /localecho: local=true asks the server to stop echoing (IAC DONT ECHO), local=false asks it
// to echo (IAC DO ECHO, as at a password prompt). The option changes when the server answers (an OptionChange event).
func (c *Conn) RequestEcho(local bool) {
	if c.raw {
		return
	}
	c.m.Session().Request(telnet.OptEcho, telnet.Them, !local)
}

// Enabled reports whether an option is on for a side.
func (c *Conn) Enabled(opt byte, side telnet.Side) bool { return c.m.Session().Enabled(opt, side) }

// Close closes the connection.
func (c *Conn) Close() error {
	var err error
	c.closeOnce.Do(func() { c.closing.Store(true); err = c.rwc.Close() })
	return err
}

// readDeadliner is what Pause needs from the transport.
type readDeadliner interface{ SetReadDeadline(time.Time) error }

// Pause stops the reader without ending the connection (the first step of a
// /restart handoff). It returns when the reader goroutine has stopped; the
// events it had already produced are still delivered, followed by Paused.
// Resume undoes it. A connection that is already closed returns ErrClosed.
func (c *Conn) Pause() error {
	if c.closing.Load() {
		return ErrClosed
	}
	rd, ok := c.rwc.(readDeadliner)
	if !ok {
		return ErrNotHandoffable
	}
	c.runMu.Lock()
	running, exited := c.running, c.exited
	c.runMu.Unlock()
	if !running {
		return nil // already paused
	}
	c.pausing.Store(true)
	_ = rd.SetReadDeadline(time.Now()) // wakes a blocked Read; a read timeout keeps TLS sessions intact
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		c.pausing.Store(false)
		_ = rd.SetReadDeadline(time.Time{})
		return errors.New("net: the reader did not stop in time")
	}
	if c.closing.Load() {
		return ErrClosed
	}
	return nil
}

// Resume restarts the reader after Pause (rollback of a failed handoff) or
// starts a connection made by Adopt.
func (c *Conn) Resume() {
	if rd, ok := c.rwc.(readDeadliner); ok {
		_ = rd.SetReadDeadline(time.Time{})
	}
	c.start()
}

// ErrNotHandoffable is returned for a connection that cannot be handed over:
// not plain TCP, not a migratable TLS session, or a raw stream.
var ErrNotHandoffable = errors.New("net: this connection cannot be handed over")

// ErrClosed is returned for a connection that has ended.
var ErrClosed = errors.New("net: connection closed")

// SetTap installs or removes (nil) a developer-tools tap; safe from any goroutine.
func (c *Conn) SetTap(t telnet.Tap) { c.m.SetTap(t) }

// OptionStates lists the telnet options' negotiated states.
func (c *Conn) OptionStates() []telnet.OptionState { return c.m.States() }

// Latency is how long the game took to answer the last timed write: the time from a write made
// while none was being timed to the next data read (Mudlet's getNetworkLatency). 0 before any
// measurement. Safe from any goroutine.
func (c *Conn) Latency() time.Duration { return time.Duration(c.latency.Load()) }

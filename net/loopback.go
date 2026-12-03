// SPDX-License-Identifier: GPL-3.0-or-later

package net

import (
	"errors"
	"io"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

// Loopback parses bytes as if a game server had sent them, with no connection: Mudlet's
// feedTelnet, wpmu.session.feed, the spec harness. The bytes go through the same telnet machine
// (negotiation, subnegotiations, GA/EOR prompts, MCCP) and charset decoder as a Conn's, and come out
// as the same events. The machine's replies go nowhere. Not safe for concurrent use: call it on
// the goroutine that owns the session (the engine loop).
type Loopback struct {
	c     *Conn
	depth int
}

// MaxFeedDepth is how deeply Feed may nest (a trigger on fed text feeding more, which feeds more):
// Mudlet's cTelnet::scmMaxLoopbackProcessingDepth.
const MaxFeedDepth = 5

// ErrFeedLoop is returned by a Feed nested MaxFeedDepth deep: probably a trigger feeding the text
// that fires it.
var ErrFeedLoop = errors.New("net: fed data nested too deeply (a feed loop)")

type discardRWC struct{}

func (discardRWC) Read([]byte) (int, error)    { return 0, io.EOF }
func (discardRWC) Write(p []byte) (int, error) { return len(p), nil }
func (discardRWC) Close() error                { return nil }

// NewLoopback returns a loopback with o's environment and handlers (o.Env nil: a new one).
// o.Raw skips the telnet machine.
func NewLoopback(o Options) *Loopback {
	c := newConn(discardRWC{}, o)
	c.byLine = true
	return &Loopback{c: c}
}

// Env is the loopback's terminal environment (its charset).
func (l *Loopback) Env() *telnet.Env { return l.c.env }

// Charset is the charset fed text is decoded in.
func (l *Loopback) Charset() string { return l.c.Charset() }

// SetCharset changes it, as Conn.SetCharset.
func (l *Loopback) SetCharset(name string) error { return l.c.SetCharset(name) }

// Feed parses data and hands each event to emit, in order, as it is parsed: an event handler that
// changes the charset changes how the rest of data decodes. A Feed from inside emit (a trigger
// feeding more) is parsed there and then, continuing the stream, as Mudlet's loopback does;
// ErrFeedLoop past MaxFeedDepth.
func (l *Loopback) Feed(data []byte, emit func(Event)) error {
	if l.depth >= MaxFeedDepth {
		return ErrFeedLoop
	}
	l.depth++
	defer func() { l.depth-- }()
	prev := l.c.sink
	l.c.sink = emit
	defer func() { l.c.sink = prev }()
	if l.c.raw {
		l.c.emit(telnet.Text{Data: append([]byte(nil), data...)})
		return nil
	}
	return l.c.m.Feed(data, l.c.emit)
}

// Depth is how many Feed calls are in progress (0 outside one).
func (l *Loopback) Depth() int { return l.depth }

// Flush ends a character left incomplete at the end of what was fed as U+FFFD and hands it to emit
// as text (nothing when none is held).
func (l *Loopback) Flush(emit func(Event)) {
	if l.c.dec == nil {
		return
	}
	if b := l.c.dec.Flush(); len(b) > 0 {
		emit(telnet.Text{Data: b})
	}
}

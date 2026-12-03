// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"fmt"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/net"
)

// ErrConnected is returned by Feed while the session has a connection (or is opening one): fed
// bytes would be mixed into the game's own stream.
var ErrConnected = errors.New("session: connected")

// charsetConn is the part of a connection that changes its charset (*net.Conn has it).
type charsetConn interface {
	Charset() string
	SetCharset(name string) error
}

// Offline returns world's session, creating one that is Closed (never connected) when the world
// has none: what a script feeds to (Feed) or sets the charset of before connecting.
func (m *Manager) Offline(world string) *Session {
	if s := m.byWorld[world]; s != nil {
		return s
	}
	m.seq++
	s := &Session{m: m, id: ID(fmt.Sprintf("s%d", m.seq)), world: world, src: core.Source(m.nextSrc.Add(1)), state: Closed, reason: "offline"}
	m.byID[s.id] = s
	m.byWorld[world] = s
	m.order = append(m.order, s)
	return s
}

// Charset is the session's charset (canonical name, net.Charsets): the connection's while
// connected, else the one chosen with SetCharset (default UTF-8).
func (s *Session) Charset() string {
	if cc, ok := s.conn.(charsetConn); ok && s.state == Connected {
		return cc.Charset()
	}
	if s.loop != nil {
		return s.loop.Charset()
	}
	if s.charset != "" {
		return s.charset
	}
	return "UTF-8"
}

// SetCharset changes the charset the game's text is decoded in and typed text is encoded in, now
// (net.Conn.SetCharset); it is kept for the session's next connection and for Feed. name is any
// spelling net.LookupCharset knows, else net.ErrUnknownCharset.
func (s *Session) SetCharset(name string) error {
	cs, err := net.LookupCharset(name)
	if err != nil {
		return err
	}
	s.charset = cs.Name()
	if s.loop != nil {
		_ = s.loop.SetCharset(cs.Name())
	}
	if cc, ok := s.conn.(charsetConn); ok && s.state == Connected {
		return cc.SetCharset(cs.Name())
	}
	return nil
}

// Charsets lists the charsets a session can use (net.Charsets).
func Charsets() []string { return net.Charsets() }

// Feed parses data as if the game had sent it, while the session is not connected (Mudlet's
// feedTelnet, wpmu.session.feed): the telnet machine, the charset decoder and the session's normal
// event path (the GMCP layer, Options.OnEvent) see it exactly as game data. A Feed from inside an
// event handler is parsed there and then (net.ErrFeedLoop past net.MaxFeedDepth). ErrConnected while connected or
// connecting. Call it on the loop.
func (s *Session) Feed(data []byte) error {
	if s.state == Connected || s.state == Connecting {
		return ErrConnected
	}
	if s.loop == nil {
		s.loop = net.NewLoopback(net.Options{})
		if s.charset != "" {
			_ = s.loop.SetCharset(s.charset)
		}
	}
	return s.loop.Feed(data, func(ev net.Event) {
		s.gmcpEvent(ev)
		if s.m.o.OnEvent != nil {
			s.m.o.OnEvent(s, ev)
		}
	})
}

// Latency is how long the game took to answer the last timed write (net.Conn.Latency, Mudlet's
// getNetworkLatency); the last measurement stays after a disconnect; 0 before any.
func (s *Session) Latency() time.Duration {
	if lc, ok := s.conn.(interface{ Latency() time.Duration }); ok {
		return lc.Latency()
	}
	return 0
}

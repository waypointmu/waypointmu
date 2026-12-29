// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// tlsauto.go: asking a silent port what it speaks. A TLS or WebSocket port says nothing to a client that does
// not begin, or closes on it. So while a connection has heard nothing from the game and nothing has been sent to
// it, a close, or a while of silence, is answered by one attempt at the next protocol on the same address: a
// plain connection is asked for TLS (under the world's certificate policy), then for a WebSocket; a TLS one
// found that way, for a secure WebSocket. What answers takes the silent connection's place. A refused
// certificate is reported and ends the session. An encrypted connection is never tried without encryption.

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/waypointmu/gtfparser"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/certpin"
	wsess "github.com/waypointmu/waypointmu/session"
)

var (
	// tlsSilence is how long a connection may say nothing before the next protocol is tried.
	tlsSilence = 5 * time.Second
	// tlsTryTimeout bounds each attempt: a port that closed on us must not stay "connecting" for long.
	tlsTryTimeout = 10 * time.Second
)

// nextKinds are the protocols s may still be tried with.
func (s *session) nextKinds() (out []string) {
	if s.heard || s.sent || s.dead() || s.relay || s.e.routes[s.id()].Choice != "" && s.e.routes[s.id()].Choice != "auto" {
		return nil
	}
	switch s.transport() {
	case KindPlain:
		if !s.tlsTried {
			out = append(out, KindTLS)
		}
		if !s.wsTried {
			out = append(out, KindWS)
		}
	case KindTLS: // only one that was found by detection: a world set to TLS is left as set
		if (s.detect || s.switched) && !s.wsTried {
			out = append(out, KindWSS)
		}
	}
	return out
}

// armProbe starts the silence timer of a new connection. Loop only.
func (e *Engine) armProbe(s *session, conn *gnet.Conn) {
	if len(s.nextKinds()) == 0 {
		return
	}
	e.loop.After(tlsSilence, func() {
		if s.conn == conn && s.open() {
			if k := s.nextKinds(); len(k) > 0 {
				e.probe(s, k, nil)
			} else {
				e.sayKind(s)
			}
		}
		e.afterTask()
	})
}

// probe tries kinds in turn for a silent connection. closed is nil while that connection is still open, else it
// finishes its close, which was held back for this. Loop only.
func (e *Engine) probe(s *session, kinds []string, closed func()) {
	old := s.conn
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(len(kinds))*tlsTryTimeout)
	s.cancel = cancel
	if closed != nil {
		s.state = gtfparser.SockConnecting
		e.publish(s)
	}
	newEnv := e.envMaker(s, s.world)
	type try struct {
		kind string
		w    gtfparser.WorldInfo
		tr   DialTrace
		addr string
	}
	var tries []*try
	for _, k := range kinds {
		x := &try{kind: k, w: s.world}
		x.w.SSL = k == KindTLS
		x.tr = DialTrace{Without: e.mxpWithout(s), Tap: e.devtoolsTap(s.id()), Connected: func(a string) { x.addr = a }}
		if k == KindTLS {
			x.tr.TLS = e.tlsCheck(x.w)
			s.tlsTried = true
		} else {
			x.tr.URL = k + "://" + net.JoinHostPort(x.w.Host, x.w.Port)
			s.wsTried = true
		}
		tries = append(tries, x)
	}
	go func() {
		defer cancel()
		var (
			conn   *gnet.Conn
			found  *try
			badTLS *DialError
		)
		for _, x := range tries {
			one, stop := context.WithTimeout(ctx, tlsTryTimeout)
			c, err := e.o.Dialer.Dial(one, x.w, newEnv(), &x.tr)
			stop()
			if err == nil {
				conn, found = c, x
				break
			}
			var de *DialError
			if errors.As(err, &de) && (de.Cert != nil || de.BadCert) {
				badTLS = de
				break
			}
		}
		e.post(func() {
			// the session ended (/dc), or the game spoke after all
			if s.dead() || s.conn != old || s.heard {
				if conn != nil {
					conn.Close()
				}
				return
			}
			switch {
			case conn != nil && !s.sent:
				e.switchTo(s, conn, found.kind, found.addr)
			case badTLS != nil:
				// a TLS port whose certificate is refused: nothing more belongs on the silent connection
				s.flushPartial()
				e.lost(s, "connect_failed", badTLS.Error())
				if badTLS.Cert != nil {
					e.tlsRefused(s, badTLS.Cert)
				} else {
					e.echoTo(s, "", "% "+badTLS.Why)
				}
			default:
				if conn != nil { // something went out meanwhile: stay where it went
					conn.Close()
				}
				e.sayKind(s)
				if closed != nil {
					closed()
				}
			}
		})
	}()
}

// switchTo puts a connection of kind in the silent one's place and remembers it for the world.
func (e *Engine) switchTo(s *session, conn *gnet.Conn, kind, addr string) {
	old := s.conn
	wasTLS := s.world.SSL
	s.world.SSL, s.kind, s.switched, s.toldKind = Encrypted(kind), kind, true, false
	s.conn = conn
	if addr != "" {
		s.addr = addr
	}
	s.state = gtfparser.SockConnected
	s.lastRecv = e.o.Now()
	old.Close()
	nowTLS := kind == KindTLS && !wasTLS && s.atOwnAddress()
	if nowTLS {
		e.host.UseTLS(s.id())
	}
	if e.tls.modes[s.world.Name] == certpin.ModeInsecure && kind == KindTLS {
		e.tlsInsecureNote(s)
	}
	s.resize()
	e.publish(s)
	s.pump = wsess.StartPump(e.loop, e.nextSource(), conn, inboxCap, e.deliver(s, conn), e.done)
	if len(s.nextKinds()) == 0 {
		e.sayKind(s)
	}
	e.armProbe(s, conn)
	e.rememberConn(s, nowTLS)
}

// deliver hands a connection's events to the session, while it is still the session's connection.
func (e *Engine) deliver(s *session, conn *gnet.Conn) func([]gnet.Event) {
	return func(batch []gnet.Event) {
		for _, ev := range batch {
			if s.conn == conn {
				e.onNet(s, ev)
			}
		}
		e.afterTask()
	}
}

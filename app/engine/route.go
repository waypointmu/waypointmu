// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// route.go: a world with several addresses (endpoints), or one to be detected. Unless the player chose a kind,
// the encrypted ones are tried first (TLS, secure WebSocket), then the others. A refused certificate stops there.
// A world that has been reached encrypted before, or one with a password to send and a known encrypted address,
// is not taken to an unencrypted one by itself.

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/net/certpin"
	"github.com/waypointmu/waypointmu/net/route"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// The kinds of endpoint (net/route).
const (
	KindTLS   = route.KindTLS
	KindWSS   = route.KindWSS
	KindPlain = route.KindPlain
	KindWS    = route.KindWS
)

// Endpoint and Route are how a world is reached (net/route).
type (
	Endpoint = route.Endpoint
	Route    = route.Route
)

// Encrypted reports whether a connection of this kind is encrypted.
func Encrypted(kind string) bool { return route.Encrypted(kind) }

// ConnectionNote is what the engine learned about a saved world's connection.
type ConnectionNote struct {
	WorldID, Name, Host string // ID is "" when the world was not opened by its saved id
	Port                int    // the world's own port
	Kind                string // what connected ("" for an offer alone)
	NowTLS              bool   // the world's own port turned out to want TLS
	OfferedTLS          int    // a TLS port the game advertised, checked
}

// SetWorldRoutes gives the engine the saved worlds' routes (TF world name -> route).
func (e *Engine) SetWorldRoutes(byName map[string]Route) {
	_ = e.Do(func() { e.routes = byName })
}

// SetConnectionSaver gives the engine the way to remember how a saved world connects (config). It runs on the
// loop, and reports whether there was such a world.
func (e *Engine) SetConnectionSaver(f func(ConnectionNote) (bool, error)) {
	_ = e.Do(func() { e.saveConn = f })
}

func (e *Engine) route(w gtfparser.WorldInfo) (Route, bool) {
	r, ok := e.routes[w.Name]
	return r, ok && strings.EqualFold(r.Host, w.Host) && strconv.Itoa(r.Port) == w.Port
}

// detectLoopback lets tests detect on this computer; a game here needs no TLS guess.
var detectLoopback = false

// plan is the route a connection to w takes (route.Plan).
func (e *Engine) plan(w gtfparser.WorldInfo) (Route, bool, bool) {
	r, ok := e.route(w)
	return route.Plan(r, ok, w.Temp, w.SSL, w.Host, detectLoopback || !route.Loopback(w.Host))
}

// sayKind tells, once a connection, what kind it is.
func (e *Engine) sayKind(s *session) {
	if s.toldKind || s.dead() || s.kindPending {
		return
	}
	s.toldKind = true
	e.echoTo(s, "", route.Line(s.transport()))
}

// transport is the kind of the session's connection.
func (s *session) transport() string {
	switch {
	case s.kind != "":
		return s.kind
	case s.world.SSL:
		return KindTLS
	}
	return KindPlain
}

// atOwnAddress reports whether s is connected to the host and port the world is defined with.
func (s *session) atOwnAddress() bool {
	return s.world.Port == s.own.Port && strings.EqualFold(s.world.Host, s.own.Host)
}

// note hands the saver what was learned about s's world; false when it was not kept.
func (e *Engine) note(s *session, n ConnectionNote) bool {
	if e.saveConn == nil {
		return false
	}
	n.WorldID, n.Name, n.Host = s.worldID, s.id(), s.own.Host
	n.Port, _ = strconv.Atoi(s.own.Port)
	kept, err := e.saveConn(n)
	if err != nil {
		e.echoTo(s, "", "% The connection's kind was not saved: "+err.Error())
	}
	return kept && err == nil
}

// rememberConn keeps how s connected.
func (e *Engine) rememberConn(s *session, nowTLS bool) {
	kind := s.transport()
	nowTLS = nowTLS && s.atOwnAddress() // another port's TLS says nothing about the world's own
	r, routed := e.route(s.own)
	if routed {
		r.Last, r.Secure = kind, r.Secure || Encrypted(kind)
		e.routes[s.own.Name] = r
	}
	if Encrypted(kind) || routed {
		e.note(s, ConnectionNote{Kind: kind, NowTLS: nowTLS})
	}
}

// offeredTLS handles a game advertising a TLS port (MSSP) on a connection that is not encrypted: the port is
// tried once, and remembered only if its certificate is accepted.
func (e *Engine) offeredTLS(s *session, value string) {
	port, err := strconv.Atoi(strings.TrimSpace(value))
	// (a relayed game is not dialed from here: that would show it this device's address)
	if err != nil || port <= 0 || port > 65535 || Encrypted(s.transport()) || s.offerTried || s.relay {
		return
	}
	s.offerTried = true
	if r, ok := e.route(s.own); ok && slices.ContainsFunc(r.Endpoints, func(p Endpoint) bool { return p.Kind == KindTLS && p.Port == port }) {
		return
	}
	w := s.world
	w.Port, w.SSL = strconv.Itoa(port), true
	tr := &DialTrace{TLS: e.tlsCheck(w)}
	env := e.connEnv()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tlsTryTimeout)
		defer cancel()
		conn, derr := e.o.Dialer.Dial(ctx, w, env, tr)
		if conn != nil {
			conn.Close()
		}
		e.post(func() {
			var de *DialError
			switch {
			case derr == nil && tr.TLS != nil && tr.TLS.Mode != certpin.ModeInsecure:
				msg := "% This game also offers TLS on port " + w.Port
				if e.note(s, ConnectionNote{OfferedTLS: port}) {
					msg += "; it will be used from the next connection"
					own, _ := strconv.Atoi(s.own.Port)
					r, ok := e.route(s.own)
					if !ok {
						r = Route{Host: s.own.Host, Port: own}
					}
					if len(r.Endpoints) == 0 {
						r.Endpoints = []Endpoint{{Kind: KindPlain}}
					}
					r.Endpoints = append(r.Endpoints, Endpoint{Kind: KindTLS, Port: port})
					if e.routes == nil {
						e.routes = map[string]Route{}
					}
					e.routes[s.own.Name] = r
				}
				e.echoTo(s, "", msg+".")
			case errors.As(derr, &de) && de.Cert != nil:
				e.echoTo(s, "", "% This game advertises TLS on port "+w.Port+", but that port's certificate was refused ("+de.Why+"). It will not be used.")
			}
		})
	}()
}

// dialRoute tries a route's endpoints in turn. On the loop.
func (e *Engine) dialRoute(s *session, w gtfparser.WorldInfo, r Route, base DialTrace, newEnv func() *telnet.Env) bool {
	port, _ := strconv.Atoi(w.Port)
	password := w.Password != "" || !s.opts.NoLogin && w.Character != "" && s.login != ""
	list, held := route.Candidates(r, w.Host, port, password)
	if len(list) == 0 && held == 0 {
		return false
	}
	type try struct {
		p  Endpoint
		w  gtfparser.WorldInfo
		tr DialTrace
	}
	var tries []try
	for _, p := range list {
		x := try{p: p, w: w, tr: base}
		x.w.Host, x.w.Port, x.w.SSL = p.Host, strconv.Itoa(p.Port), p.Kind == KindTLS
		x.tr.TLS = nil
		switch p.Kind {
		case KindTLS:
			x.tr.TLS = e.tlsCheck(x.w)
		case KindWS, KindWSS:
			x.tr.URL = p.URL
			if x.tr.URL == "" {
				x.tr.URL = p.Kind + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
			}
		}
		tries = append(tries, x)
	}
	heldWhy := ""
	if held > 0 {
		why := "it has been reached encrypted before"
		if !r.Secure {
			why = "a saved password would be sent"
		}
		heldWhy = "% Not connecting without encryption by itself: " + why + ". To do it anyway, set this world's connection to plain."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	s.cancel = cancel
	go func() {
		defer cancel()
		said := map[string]bool{}
		for i, x := range tries {
			// after a silent guess (TLS, then plain at the same address) the player is not told
			// again that the address is being tried
			quiet := i > 0 && tries[i-1].p.Guess
			try := x.tr.Try
			x.tr.Try = func(a string) {
				if try != nil && !(quiet && said[a]) {
					try(a)
				}
				said[a] = true
			}
			limit := 20 * time.Second
			if x.p.Guess {
				limit = tlsSilence
			}
			one, stop := context.WithTimeout(ctx, limit)
			conn, derr := e.o.Dialer.Dial(one, x.w, newEnv(), &x.tr)
			stop()
			var de *DialError
			cert := errors.As(derr, &de) && (de.Cert != nil || de.BadCert)
			last := derr == nil || cert || i == len(tries)-1 || ctx.Err() != nil
			e.post(func() {
				if s.dead() {
					if conn != nil {
						conn.Close()
					}
					return
				}
				s.world.Host, s.world.Port, s.world.SSL, s.kind = x.w.Host, x.w.Port, Encrypted(x.p.Kind), x.p.Kind
				s.tlsTried = s.tlsTried || x.p.Kind == KindTLS
				if !last {
					if !x.p.Guess {
						e.echoTo(s, "", "% "+route.KindName(x.p.Kind)+" at "+x.w.Host+" "+x.w.Port+" failed: "+derr.Error()+". Trying the next address.")
					}
					return
				}
				if derr != nil && heldWhy != "" && !cert {
					e.echoTo(s, "", heldWhy)
				}
				if derr == nil && x.tr.TLS != nil && x.tr.TLS.Mode == certpin.ModeInsecure {
					e.tlsInsecureNote(s)
				}
				e.connected(s, conn, derr)
			})
			if last {
				return
			}
		}
		e.post(func() { // nothing left to try
			if !s.dead() {
				e.echoTo(s, "", heldWhy)
				e.connected(s, nil, &DialError{Addr: w.Host + " " + w.Port, Why: "No encrypted address to try"})
			}
		})
	}()
	return true
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

// plain.go: a world that detects its encryption never loses it by itself. When its encrypted
// connection fails and an unencrypted one might work, a phone's session ends as NeedsPlain and the
// player answers (AllowPlain).

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/waypointmu/gtfparser"
)

// NeedsPlain is the EndReason of a session that waits for the player: connect without encryption?
// EndDetail says why it was not done by itself.
const NeedsPlain = "needs_plain_ok"

const (
	plainSecure   = "this world has been reached encrypted before"
	plainPassword = "a saved password would be sent"
)

// plainWhy is why the connection about to be made may not drop to plain by itself, and so has to be
// asked about if it fails ("": nothing to ask).
func (e *Engine) plainWhy(s *session, w gtfparser.WorldInfo) string {
	r, ok := e.route(w)
	if !e.phone() || !ok || r.Choice != "" && r.Choice != "auto" {
		return ""
	}
	if r.Secure {
		return plainSecure
	}
	for _, p := range r.Endpoints {
		if Encrypted(p.Kind) && !p.Guess && (w.Password != "" || !s.opts.NoLogin && w.Character != "" && s.login != "") {
			return plainPassword
		}
	}
	return ""
}

// askPlain marks s as waiting for the player, if its game answers without encryption at all: a game
// that is down, or a phone that is offline, is nothing to ask about. Nothing is sent. On the loop.
func (e *Engine) askPlain(s *session) {
	w, why := s.world, s.plainAsk
	w.Host, w.Port, w.SSL = s.own.Host, s.own.Port, false
	if r, ok := e.route(s.own); ok {
		for _, p := range r.Endpoints {
			if p.Kind == KindPlain {
				if p.Host != "" {
					w.Host = p.Host
				}
				if p.Port != 0 {
					w.Port = strconv.Itoa(p.Port)
				}
			}
		}
	}
	env := e.connEnv()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tlsTryTimeout)
		defer cancel()
		conn, err := e.o.Dialer.Dial(ctx, w, env, &DialTrace{})
		if err != nil {
			return
		}
		conn.Close()
		e.post(func() {
			if e.sessions[s.id()] == s && s.dead() {
				e.needPlain(s, why)
			}
		})
	}()
}

func (e *Engine) needPlain(s *session, why string) {
	s.endReason, s.endDetail = NeedsPlain, why
	e.echoTo(s, "", "% The encrypted connection failed. Not connecting without encryption by itself: "+why+".")
	e.publish(s)
}

// relayNeedsPlain reports a relay's failure that is the game's TLS not working, as distinct from a
// refused certificate (no reason to fall back) or a game that is down.
func relayNeedsPlain(detail string) bool {
	if strings.Contains(detail, "certificate") || strings.Contains(detail, "x509") {
		return false
	}
	for _, sign := range []string{"tls:", "EOF", "connection reset"} {
		if strings.Contains(detail, sign) {
			return true
		}
	}
	return false
}

// AllowPlain answers a NeedsPlain session: connect it again without encryption, this once or as the
// world's setting from now on (the caller saves that).
func (e *Engine) AllowPlain(id string, always bool) (SessionInfo, error) {
	var err error
	_ = e.Do(func() {
		s := e.sessions[id]
		if s == nil || !s.dead() || s.endReason != NeedsPlain {
			err = errors.New("that connection is not waiting for an answer")
			return
		}
		if e.plainOnce == nil {
			e.plainOnce = map[string]bool{}
		}
		e.plainOnce[id] = true
		if r, ok := e.routes[id]; ok && always {
			r.Choice = KindPlain
			e.routes[id] = r
		}
	})
	if err != nil {
		return SessionInfo{}, err
	}
	return e.Reconnect(id)
}

// relayTarget sets what the relay is asked for: the game's address, TLS, or (mode) to find out.
func (e *Engine) relayTarget(w gtfparser.WorldInfo) (gtfparser.WorldInfo, string) {
	r, ok := e.route(w)
	switch {
	case ok && r.Choice == KindPlain:
		w.SSL = false
	case ok && (r.Choice == KindWS || r.Choice == KindWSS):
		return w, r.Choice
	case ok && r.Choice == KindTLS:
		w.SSL = true
	case w.SSL:
	case ok && r.Choice == "auto" || !ok && w.Temp:
		for _, p := range r.Endpoints { // the catalog's TLS port
			if p.Kind == KindTLS && !p.Guess {
				if p.Host != "" {
					w.Host = p.Host
				}
				if p.Port != 0 {
					w.Port = strconv.Itoa(p.Port)
				}
				w.SSL = true
				return w, ""
			}
		}
		switch {
		case r.Secure:
			w.SSL = true
		case r.Last != KindPlain:
			return w, "auto"
		}
	}
	return w, ""
}

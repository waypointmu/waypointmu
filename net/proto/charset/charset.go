// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package charset implements the TELNET CHARSET option (RFC 2066): when the
// server sends REQUEST with a list of charsets we accept UTF-8 (or ISO-8859-1
// as a fallback) and record the choice in the shared Env.
package charset

import (
	"strings"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

func init() { telnet.Register(func() telnet.Handler { return &H{} }) }

const (
	request  = 1
	accepted = 2
	rejected = 3
)

// H is the handler.
type H struct{}

func (*H) Option() byte { return telnet.OptCharset }
func (*H) Name() string { return "charset" }
func (*H) Policy() telnet.Policy {
	return telnet.Policy{AcceptUs: true, AcceptThem: true}
}
func (*H) OnNegotiate(s *telnet.Session, side telnet.Side, on bool) {}

// Lookup maps a charset name a server offers onto the canonical name of a charset the connection
// can decode ("" when it cannot). The net package sets it (it owns the charsets); nil knows only
// UTF-8, ISO-8859-1 and US-ASCII.
var Lookup func(name string) string

func lookup(name string) string {
	if Lookup != nil {
		return Lookup(name)
	}
	for _, k := range []string{"UTF-8", "ISO-8859-1", "US-ASCII"} {
		if strings.EqualFold(name, k) {
			return k
		}
	}
	return ""
}

// Choose picks a charset from a server offer, as Mudlet does (RFC 2066 leaves the choice to the
// client): the charset in use when it is on offer, else the first one offered that the connection
// can decode. It returns the name as offered (for the ACCEPTED reply) and its canonical name.
func Choose(offer []string, current string) (offered, canonical string) {
	for _, o := range offer {
		c := lookup(o)
		if c == "" {
			continue
		}
		if offered == "" {
			offered, canonical = o, c
		}
		if strings.EqualFold(c, current) {
			return o, c
		}
	}
	return offered, canonical
}

func (*H) OnSubneg(s *telnet.Session, data []byte) bool {
	if len(data) < 1 {
		return true
	}
	switch data[0] {
	case request:
		rest := data[1:]
		if len(rest) >= 1 && strings.HasPrefix(string(rest), "[TTABLE]") { // skip translation table version
			rest = rest[9:]
		}
		if len(rest) == 0 {
			s.Subneg(telnet.OptCharset, []byte{rejected})
			return true
		}
		sep := rest[0]
		offer := strings.Split(string(rest[1:]), string(sep))
		c, name := Choose(offer, s.Env().Snapshot().Charset)
		if c == "" {
			s.Subneg(telnet.OptCharset, []byte{rejected})
			return true
		}
		s.Subneg(telnet.OptCharset, append([]byte{accepted}, c...))
		s.Env().Do(func(e *telnet.EnvInfo) { e.Charset, e.UTF8 = name, name == "UTF-8" })
		// tell the client: what the input bar offers (emoji) depends on it (docs/design/18, A1)
		s.Emit(telnet.Message{Proto: "charset", Name: name})
	}
	return true
}

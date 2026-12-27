// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package charset implements the TELNET CHARSET option (RFC 2066): when the
// server sends REQUEST with a list of charsets we pick one we can decode (see Choose) and record
// the choice in the shared Env.
package charset

import (
	"strings"

	"github.com/waypointmu/waypointmu/net/telnet"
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
	for _, k := range []string{"UTF-8", "ISO-8859-1", "ASCII", "US-ASCII"} {
		if strings.EqualFold(name, k) {
			return strings.TrimPrefix(k, "US-")
		}
	}
	return ""
}

// Choose picks a charset from a server offer; RFC 2066 leaves the choice to the one asked. The
// rule, in order: the charset the player chose on purpose (override: a world's setting, or one set
// for the connection) when it is on offer; else UTF-8; else the first charset offered that we can
// decode, but an 8-bit one before an ASCII-only name (a game that offers "US-ASCII, ISO-8859-1" is
// not asking for ASCII). A charset we cannot decode is never chosen. It returns the name as offered
// (for the ACCEPTED reply) and its canonical name, both "" when nothing offered can be decoded.
func Choose(offer []string, override string) (offered, canonical string) {
	var first, firstC, ascii, asciiC, utf, utfC string
	for _, o := range offer {
		c := lookup(strings.TrimSpace(o))
		if c == "" {
			continue
		}
		switch {
		case override != "" && strings.EqualFold(c, override):
			return o, c
		case c == "UTF-8":
			if utf == "" {
				utf, utfC = o, c
			}
		case c == "ASCII":
			if ascii == "" {
				ascii, asciiC = o, c
			}
		default:
			if first == "" {
				first, firstC = o, c
			}
		}
	}
	switch {
	case utf != "":
		return utf, utfC
	case first != "":
		return first, firstC
	}
	return ascii, asciiC
}

// ParseRequest splits the body of a CHARSET REQUEST (after the REQUEST byte) into the offered
// names. A leading "[TTABLE]" and its version byte are skipped (we never use translation tables);
// the next byte is the separator. Empty items (a trailing separator, "a;;b") are dropped.
func ParseRequest(rest []byte) []string {
	if strings.HasPrefix(string(rest), "[TTABLE]") {
		if len(rest) < 9 {
			return nil
		}
		rest = rest[9:]
	}
	if len(rest) < 2 {
		return nil
	}
	var out []string
	for _, o := range strings.Split(string(rest[1:]), string(rest[0])) {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

func (*H) OnSubneg(s *telnet.Session, data []byte) bool {
	if len(data) < 1 {
		return true
	}
	switch data[0] {
	case request:
		c, name := Choose(ParseRequest(data[1:]), s.Env().Snapshot().PrefCharset)
		if c == "" {
			s.Subneg(telnet.OptCharset, []byte{rejected})
			return true
		}
		s.Subneg(telnet.OptCharset, append([]byte{accepted}, c...))
		// Our side switches now, right after ACCEPTED is queued: the server switches when it reads
		// it, so everything after it on the wire is in the new charset. A game's choice is not the
		// player's, so a byte that is not valid in it is still read leniently (StrictCharset stays).
		s.Env().Do(func(e *telnet.EnvInfo) {
			e.Charset, e.UTF8, e.CharsetSource = name, name == "UTF-8", telnet.CharsetNegotiated
		})
		// tell the client: what the input bar offers (emoji) depends on it (docs/design/18, A1)
		s.Emit(telnet.Message{Proto: "charset", Name: name, Raw: telnet.CharsetNegotiated})
	}
	return true
}

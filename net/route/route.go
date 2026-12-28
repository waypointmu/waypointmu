// SPDX-License-Identifier: GPL-3.0-or-later

// Package route is how the clients decide what kind of connection a world gets: the order its addresses are tried
// in, what is never done by itself (dropping to no encryption), how a pasted address reads, and finding out what a
// port speaks (detect.go). The desktop engine, the terminal client, the relay and the web client share it.
package route

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// The kinds of endpoint, in the order they are tried.
const (
	KindTLS   = "tls"
	KindWSS   = "wss"
	KindPlain = "plain"
	KindWS    = "ws"
)

var kindOrder = []string{KindTLS, KindWSS, KindPlain, KindWS}

// Encrypted reports whether a connection of this kind is encrypted.
func Encrypted(kind string) bool { return kind == KindTLS || kind == KindWSS }

// Endpoint is one address of a world. Host and Port default to the world's; URL is the WebSocket address of a
// ws or wss endpoint (without it, the scheme and Host:Port).
type Endpoint struct {
	Kind string
	Host string
	Port int
	URL  string
	// Guess marks the TLS attempt made while detecting a new world: its failure is not news, and it does not
	// count as a known encrypted address.
	Guess bool `json:"-"`
}

// Route is how a saved world is reached.
type Route struct {
	// Host and Port are the world's own address: the route applies only to a definition that still has it.
	Host      string
	Port      int
	Endpoints []Endpoint
	Choice    string // "": as the world says; "auto": detect; else only endpoints of this kind
	Last      string // the kind that connected last
	Secure    bool   // an encrypted connection has worked
}

// Candidates are the endpoints to try, in order, and how many unencrypted ones were left out for safety.
func Candidates(r Route, host string, port int, password bool) (out []Endpoint, held int) {
	all := r.Endpoints
	choice := r.Choice
	if choice == "auto" {
		choice = ""
	}
	if choice != "" && !slices.ContainsFunc(all, func(p Endpoint) bool { return p.Kind == choice }) {
		all = []Endpoint{{Kind: choice}} // the player's choice on the world's own address
	}
	encrypted := slices.ContainsFunc(all, func(p Endpoint) bool { return Encrypted(p.Kind) && !p.Guess })
	// within the encrypted and the others, what worked last goes first
	rank := func(p Endpoint) int {
		n := 2 * slices.Index(kindOrder, p.Kind)
		if p.Kind == r.Last {
			n = 2*slices.Index(kindOrder, p.Kind) - 3
		}
		if !Encrypted(p.Kind) {
			n += 100
		}
		return n
	}
	all = slices.Clone(all)
	slices.SortStableFunc(all, func(a, b Endpoint) int { return rank(a) - rank(b) })
	for _, p := range all {
		if !slices.Contains(kindOrder, p.Kind) || choice != "" && choice != p.Kind {
			continue
		}
		if p.Host == "" {
			p.Host = host
		}
		if p.Port == 0 {
			p.Port = port
		}
		if choice == "" && !Encrypted(p.Kind) && (r.Secure || password && encrypted) {
			held++
			continue
		}
		out = append(out, p)
	}
	return out, held
}

// KindName is how a kind of connection is told to the player.
func KindName(kind string) string {
	switch kind {
	case KindTLS:
		return "TLS (encrypted)"
	case KindWSS:
		return "secure WebSocket (encrypted)"
	case KindWS:
		return "WebSocket, not encrypted"
	}
	return "plain text, not encrypted"
}

// Line is what a client says after connecting.
func Line(kind string) string { return "% Connection: " + KindName(kind) + "." }

// Loopback reports a host on this computer: no TLS guess is made for it.
func Loopback(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

// Plan is the route a connection to a world takes, if it is not simply its host, port and TLS flag. r is the
// world's recorded route and has whether there is one; temp a world made by /connect host port; ssl its TLS flag;
// guess false for a host that needs no TLS guess. detect reports a world to be detected: one added with no kind
// chosen. A host that is a ws:// or wss:// address is that endpoint.
func Plan(r Route, has, temp, ssl bool, host string, guess bool) (out Route, detect, ok bool) {
	if !has {
		r = Route{}
	}
	if e, isAddr, err := Address(host); isAddr && err == nil && (e.Kind == KindWS || e.Kind == KindWSS) {
		r.Endpoints = []Endpoint{e}
		return r, false, true
	}
	detect = !ssl && (r.Choice == "auto" || r.Choice == "" && !has && temp)
	if detect && len(r.Endpoints) == 0 {
		switch {
		case r.Last != "" && r.Last != KindPlain:
			r.Endpoints = []Endpoint{{Kind: r.Last}}
		case r.Last == "" && guess:
			r.Endpoints = []Endpoint{{Kind: KindTLS, Guess: true}, {Kind: KindPlain}}
		}
	}
	return r, detect, len(r.Endpoints) > 0 || r.Choice != "" && r.Choice != "auto"
}

// Address reads a pasted address: telnet://host:port (detected), telnets:// (TLS), ws://, wss://, http://
// (WebSocket) and https:// (secure WebSocket). ok is false for text with no "://", which is a host name.
func Address(s string) (e Endpoint, ok bool, err error) {
	if !strings.Contains(s, "://") {
		return e, false, nil
	}
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Hostname() == "" {
		return e, false, fmt.Errorf("not an address: %q", s)
	}
	def := 0
	switch strings.ToLower(u.Scheme) {
	case "telnet":
		e.Kind, def = "auto", 23
	case "telnets", "tls", "ssl":
		e.Kind, def = "tls", 992
	case "ws", "http":
		e.Kind, def, u.Scheme = "ws", 80, "ws"
	case "wss", "https":
		e.Kind, def, u.Scheme = "wss", 443, "wss"
	default:
		return e, false, fmt.Errorf("not an address this client connects to: %q", s)
	}
	e.Host, e.Port = u.Hostname(), def
	if p := u.Port(); p != "" {
		if e.Port, err = strconv.Atoi(p); err != nil || e.Port < 1 || e.Port > 65535 {
			return e, false, fmt.Errorf("bad port in %q", s)
		}
	}
	if e.Kind == "ws" || e.Kind == "wss" {
		u.User = nil
		e.URL = u.String()
	}
	return e, true, nil
}

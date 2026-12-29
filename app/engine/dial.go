// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/waypointmu/gtfparser"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/certpin"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// Dialer opens a connection to a world (wpmu's dialer: every address of the host, raced as RFC 8305
// says).
type Dialer interface {
	Dial(ctx context.Context, w gtfparser.WorldInfo, env *telnet.Env, tr *DialTrace) (*gnet.Conn, error)
}

// DialTrace receives the connection's progress; every field is optional.
type DialTrace struct {
	Try    func(addr string)
	Failed func(addr, why string)
	// Connected is the address ("ip port") the connection was made to.
	Connected func(addr string)
	// Without are the telnet options to refuse (MXP, option 91, when it is off).
	Without []byte
	// TLS is the certificate policy of a TLS world (tlscheck.go); nil verifies.
	TLS *certpin.Check
	// URL is the WebSocket address of a ws or wss endpoint; empty dials the world's host and port.
	URL string
	// Tap is the Developer Tools tap for the connection (nil: none).
	Tap telnet.Tap
	// From is how far this client has seen the game a relay holds, to be given what came after.
	From *gnet.Position
	// Resumed says the connection took up a game that was already running, so no login is sent.
	Resumed func()
	// Mode asks a relay to find the game's kind out ("auto", "ws", "wss"; "": as the world's TLS
	// flag says), and Kind is told what the connection turned out to be when the game is first
	// heard ("": what was asked for).
	Mode string
	Kind func(kind string)
}

func (t *DialTrace) try(a string) {
	if t != nil && t.Try != nil {
		t.Try(a)
	}
}

func (t *DialTrace) failed(a, why string) {
	if t != nil && t.Failed != nil {
		t.Failed(a, why)
	}
}

func (t *DialTrace) connected(a string) {
	if t != nil && t.Connected != nil {
		t.Connected(a)
	}
}

// DialError says why a connection could not be made.
type DialError struct {
	Lookup bool
	Addr   string
	Why    string
	// Host ("host port") and Tried are set when more than one address was tried: each address
	// with why it failed ("::1 4101: Connection refused"), in order.
	Host  string
	Tried []string
	// Cert is set when the server's TLS certificate was refused.
	Cert *certpin.Error
	// BadCert is set when any certificate was refused, a secure WebSocket's included.
	BadCert bool
}

// Error is "127.0.0.1 4101: Connection refused", or with several addresses tried
// "localhost 4101: ::1 Connection refused, 127.0.0.1 Connection refused".
func (e *DialError) Error() string {
	if e.Lookup {
		return e.Why
	}
	if len(e.Tried) > 1 {
		parts := make([]string, len(e.Tried))
		for i, t := range e.Tried {
			addr, why, _ := strings.Cut(t, ": ")
			ip, _, _ := strings.Cut(addr, " ")
			parts[i] = ip + " " + why
		}
		return e.Host + ": " + strings.Join(parts, ", ")
	}
	return e.Addr + ": " + e.Why
}

// NetDialer dials over TCP or TLS.
type NetDialer struct{}

// Dial implements Dialer. Every address the world's host resolves to is tried, raced as RFC 8305
// says (the engine's dialer: the families interleaved, the next address a quarter second after the
// last or as soon as it fails), so localhost reaches a game listening on 127.0.0.1 only although
// macOS resolves it to ::1 first. Each attempt is TinyFugue's "Trying to connect", each one that
// fails before the last its ICONFAIL, and the last failure the error. A TLS world handshakes with
// its host name (SNI, verification, pins), never the address.
func (NetDialer) Dial(ctx context.Context, w gtfparser.WorldInfo, env *telnet.Env, tr *DialTrace) (*gnet.Conn, error) {
	var tp gnet.Transport = gnet.TCP{Timeout: 15 * time.Second}
	if w.SSL {
		ck := &certpin.Check{Mode: certpin.ModeVerify, Host: w.Host}
		if tr != nil && tr.TLS != nil {
			ck = tr.TLS
		}
		tp = gnet.TLS{Timeout: 15 * time.Second, ServerName: w.Host, Check: ck}
	}
	if tr != nil && tr.URL != "" {
		tp = gnet.WS{URL: tr.URL}
	}
	if env == nil {
		env = telnet.NewEnv()
	}
	var without []byte
	var tap telnet.Tap
	if tr != nil {
		without, tap = tr.Without, tr.Tap
	}
	a := &attempts{tr: tr}
	dctx := gnet.WithDialTrace(ctx, a.trace())
	conn, err := gnet.Dial(dctx, tp, w.Host, w.Port, gnet.Options{Env: env, Without: without, Tap: tap})
	if err == nil {
		a.flush()
		tr.connected(a.won)
		return conn, nil
	}
	return nil, a.dialError(w, err)
}

// attempts turns the engine's dial trace into TinyFugue's messages. A failure is held until the
// next event shows it was not the last (then it is ICONFAIL): the last one is the CONFAIL.
type attempts struct {
	tr      *DialTrace
	held    string // "ip port" of the failure not yet reported
	heldWhy string
	last    string // "ip port" of the last attempt started
	won     string // "ip port" that connected
	tried   []string
}

func (a *attempts) trace() *gnet.DialTrace {
	return &gnet.DialTrace{
		Try: func(addr string) {
			a.flush()
			a.last = addr
			a.tr.try(addr)
		},
		Failed: func(addr string, err error) {
			a.flush()
			a.held, a.heldWhy = addr, strerror(err)
			a.tried = append(a.tried, addr+": "+a.heldWhy)
		},
		Connected: func(addr string) {
			a.flush()
			a.won = addr
		},
	}
}

// flush reports the held failure as one that was not the last.
func (a *attempts) flush() {
	if a.held != "" {
		a.tr.failed(a.held, a.heldWhy)
		a.held = ""
	}
}

// dialError is err as TinyFugue reports it.
func (a *attempts) dialError(w gtfparser.WorldInfo, err error) *DialError {
	if de, ok := errors.AsType[*net.DNSError](err); ok {
		return &DialError{Lookup: true, Why: lookupWhy(de)}
	}
	if a.held != "" { // no address connected: the last failure is the error
		de := &DialError{Addr: a.held, Why: a.heldWhy}
		if len(a.tried) > 1 {
			de.Host, de.Tried = w.Host+" "+w.Port, a.tried
		}
		return de
	}
	// an address answered and the TLS handshake failed there: another address would not change
	// a certificate's verdict
	addr := a.won
	if addr == "" {
		addr = a.last
	}
	if addr == "" {
		addr = w.Host + " " + w.Port
	}
	if ce, ok := certpin.AsError(err); ok {
		return &DialError{Addr: addr, Why: capitalize(ce.Error()), Cert: ce}
	}
	return &DialError{Addr: addr, Why: strerror(err), BadCert: strings.Contains(err.Error(), "failed to verify certificate")}
}

// viaAddr is " at 127.0.0.1 4101", the address a host name connected to ("" when the host is that
// address, or none is known).
func viaAddr(host, addr string) string {
	ip, _, _ := strings.Cut(addr, " ")
	if ip == "" || ip == strings.Trim(host, "[]") {
		return ""
	}
	return " at " + addr
}

func lookupWhy(err error) string {
	if de, ok := errors.AsType[*net.DNSError](err); ok {
		switch {
		case de.IsNotFound:
			return "Unknown host"
		case de.IsTimeout || de.IsTemporary:
			return "Host name lookup failure"
		}
	}
	return capitalize(err.Error())
}

func strerror(err error) string {
	if en, ok := errors.AsType[syscall.Errno](err); ok {
		return capitalize(en.Error())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "Operation timed out"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "Operation timed out"
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	return capitalize(msg)
}

func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

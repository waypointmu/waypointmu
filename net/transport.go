// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package net is the transport and protocol stack: byte transports (tcp, tls)
// and Conn, which runs the telnet machine over one and yields typed events.
// It has no knowledge of the interpreter or the UI.
package net

import (
	"context"
	"crypto/tls"
	"net"
	"time"

	"github.com/itsnotyoutoday/waypointmu/net/certpin"
	"github.com/itsnotyoutoday/waypointmu/net/tlsmigrate"
)

// Transport opens a byte stream to host:port.
type Transport interface {
	Dial(ctx context.Context, host, port string) (net.Conn, error)
	Name() string
}

// TCP is a plain TCP transport.
type TCP struct{ Timeout time.Duration }

func (TCP) Name() string { return "tcp" }

// Dial connects to host (a name or a literal address): every address a name resolves to is
// tried, raced as RFC 8305 says (dialer.go), within Timeout (0: none). When none connects the
// error is a *DialError listing each attempt; a DialTrace on ctx (WithDialTrace) follows them.
func (t TCP) Dial(ctx context.Context, host, port string) (net.Conn, error) {
	return dialHost(ctx, host, port, t.Timeout)
}

// TLS is TCP wrapped in TLS. With Check set, the certificate policy is the check's
// (verify, pin or insecure: package certpin) and a refusal is a *certpin.Error carrying the
// certificate's fingerprint; the clients always set it. Without Check, Verify=false skips
// certificate verification (kept for tests and callers with their own Config).
type TLS struct {
	Timeout    time.Duration
	Verify     bool
	ServerName string
	Config     *tls.Config    // optional base config
	Check      *certpin.Check // the certificate policy; overrides Verify
}

func (TLS) Name() string { return "tls" }

// Dial connects as TCP does (every address of host, raced; a DialTrace on ctx follows them),
// then handshakes with the server name: ServerName, else host, never the address that
// answered, so SNI and the certificate check (and a per-world pin) are against the name. The session is made with the vendored,
// migratable crypto/tls (internal/net/tlsmigrate) so that it can be handed to
// a new process by /restart; a tls.Config it cannot express falls back to the
// standard library (such a session works but cannot be carried).
func (t TLS) Dial(ctx context.Context, host, port string) (net.Conn, error) {
	cfg := &tls.Config{}
	if t.Config != nil {
		cfg = t.Config.Clone()
	}
	cfg.ServerName = host
	if t.ServerName != "" {
		cfg.ServerName = t.ServerName
	}
	if t.Check != nil {
		ck := *t.Check
		if ck.Host == "" {
			ck.Host = cfg.ServerName
		}
		cfg = ck.Apply(cfg)
	} else {
		cfg.InsecureSkipVerify = !t.Verify //nolint:gosec // user-selected
	}
	raw, err := dialHost(ctx, host, port, t.Timeout)
	if err != nil {
		return nil, err
	}
	type tlsConn interface {
		net.Conn
		HandshakeContext(context.Context) error
	}
	var tc tlsConn
	if mc, err := tlsmigrate.Client(raw, cfg); err == nil {
		tc = mc
	} else {
		tc = tls.Client(raw, cfg)
	}
	if err := tc.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return tc, nil
}

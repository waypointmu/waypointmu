// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !js

package net

// The TLS transport. A browser build has none (a page cannot open a socket; the relay or the
// browser's own WebSocket does the TLS), and so carries no crypto/tls or x509.

import (
	"context"
	"crypto/tls"
	"net"
	"time"

	"github.com/waypointmu/waypointmu/net/certpin"
	"github.com/waypointmu/waypointmu/net/tlsmigrate"
)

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

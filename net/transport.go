// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package net is the transport and protocol stack: byte transports (tcp, tls)
// and Conn, which runs the telnet machine over one and yields typed events.
// It has no knowledge of the interpreter or the UI.
package net

import (
	"context"
	"net"
	"time"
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

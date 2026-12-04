// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"context"
	"net"
	"time"
)

// Interleave and DialAddrs open dialer.go's internals to the tests.
var Interleave = interleave

func DialAddrs(ctx context.Context, host, port string, addrs []string, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return race(ctx, host, port, addrs, traceFrom(ctx))
}

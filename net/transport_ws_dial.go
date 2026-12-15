// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !js

package net

import (
	"context"
	"fmt"
	"net"
	"net/http"

	"github.com/coder/websocket"
)

// Dial connects and returns the byte stream. The server must choose one of the subprotocols
// asked for; a server that chooses none is refused.
func (t WS) Dial(ctx context.Context, host, port string) (net.Conn, error) {
	u, err := t.url(host, port)
	if err != nil {
		return nil, err
	}
	subs := t.subprotocols()
	c, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{Subprotocols: subs})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusBadRequest {
			return nil, fmt.Errorf("net: %s: the server speaks none of %v", u, subs)
		}
		return nil, fmt.Errorf("net: %s: %w", u, err)
	}
	if c.Subprotocol() == "" {
		c.Close(websocket.StatusPolicyViolation, "no subprotocol chosen")
		return nil, fmt.Errorf("net: %s: the server chose no subprotocol", u)
	}
	// The dial context ends when the handshake returns (session.Connect cancels it); the net.Conn
	// must outlive it, or every read fails with "context canceled". Close ends the connection.
	return websocket.NetConn(context.Background(), c, websocket.MessageBinary), nil
}

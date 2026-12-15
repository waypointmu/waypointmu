// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js

package net

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// A browser build carries no WebSocket library (the one the other builds use brings net/http,
// crypto/tls and x509 with it): the program that builds it registers a dialer.

// WebSocketConn is a registered dialer's connection: binary messages read as one stream.
type WebSocketConn interface {
	net.Conn
	// Subprotocol is what the server chose; "" for none.
	Subprotocol() string
	// Refuse closes a connection whose server broke the protocol, saying why.
	Refuse(reason string) error
}

// WebSocketDialer connects to a ws:// or wss:// URL, offering subprotocols.
type WebSocketDialer func(ctx context.Context, url string, subprotocols []string) (WebSocketConn, error)

// ErrNoWebSocket: nothing was registered.
var ErrNoWebSocket = errors.New("net: WebSocket is not available on this platform")

var webSocket WebSocketDialer

// RegisterWebSocket sets the program's dialer, once, before the first dial.
func RegisterWebSocket(d WebSocketDialer) {
	if webSocket != nil {
		panic("net: a WebSocket dialer is already registered")
	}
	webSocket = d
}

// Dial connects and returns the byte stream. The server must choose one of the subprotocols
// asked for; a server that chooses none is refused.
func (t WS) Dial(ctx context.Context, host, port string) (net.Conn, error) {
	u, err := t.url(host, port)
	if err != nil {
		return nil, err
	}
	if webSocket == nil {
		return nil, ErrNoWebSocket
	}
	c, err := webSocket(ctx, u, t.subprotocols())
	if err != nil {
		return nil, fmt.Errorf("net: %s: failed to WebSocket dial %q: %w", u, u, err)
	}
	if c.Subprotocol() == "" {
		c.Refuse("no subprotocol chosen")
		return nil, fmt.Errorf("net: %s: the server chose no subprotocol", u)
	}
	return c, nil
}

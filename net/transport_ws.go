// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
)

// WS is a WebSocket transport: the telnet stream in binary frames, as the mudstandards.org
// subprotocol defines (docs/design/15-web.md). It builds everywhere, so a desktop client can use
// it against a game's web port too, and a browser build uses it instead of TCP or TLS.
type WS struct {
	URL          string   // ws://host:port/path or wss://...; empty means the host/port of Dial
	Relay        bool     // append the target as ?host=&port=&tls=&device=: the endpoint is a relay that dials the game
	TLS          bool     // the game target uses TLS (the relay's tls=1, or a wss:// direct URL)
	Device       string   // the browser's stable device id, so a relay holds and reattaches its session
	AccessToken  string   // an authenticated player's relay token (?access_token=)
	Fresh        bool     // ask the relay for a new game connection, ending any it holds for this target
	Subprotocols []string // offered in preference order; default {"telnet.mudstandards.org", "telnet"}
}

// Name implements Transport.
func (WS) Name() string { return "ws" }

// Dial connects and returns the byte stream. The server must choose one of the subprotocols
// asked for; a server that chooses none is refused.
func (t WS) Dial(ctx context.Context, host, port string) (net.Conn, error) {
	u, err := t.url(host, port)
	if err != nil {
		return nil, err
	}
	subs := t.Subprotocols
	if len(subs) == 0 {
		subs = []string{"telnet.mudstandards.org", "telnet"}
	}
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

// url resolves the WebSocket URL from the transport and the dial target.
func (t WS) url(host, port string) (string, error) {
	raw := strings.TrimSpace(t.URL)
	if raw == "" {
		scheme := "ws"
		if t.TLS {
			scheme = "wss"
		}
		raw = scheme + "://" + net.JoinHostPort(host, port)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("net: %w", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return "", fmt.Errorf("net: %q is not a ws:// or wss:// URL", raw)
	}
	if u.Host == "" {
		u.Host = net.JoinHostPort(host, port)
	}
	if t.Relay {
		q := u.Query()
		q.Set("host", host)
		q.Set("port", port)
		if t.TLS {
			q.Set("tls", "1")
		}
		if t.Device != "" {
			q.Set("device", t.Device)
		}
		if t.AccessToken != "" {
			q.Set("access_token", t.AccessToken)
		}
		if t.Fresh {
			q.Set("fresh", "1")
		}
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// WS is a WebSocket transport: the telnet stream in binary frames, as the mudstandards.org
// subprotocol defines (docs/design/15-web.md). It builds everywhere, so a desktop client can use
// it against a game's web port too, and a browser build uses it instead of TCP or TLS. Dial is in
// transport_ws_dial.go; in a browser build it goes through the registered dialer (transport_ws_js.go).
type WS struct {
	URL          string   // ws://host:port/path or wss://...; empty means the host/port of Dial
	Relay        bool     // append the target as ?host=&port=&tls=&device=: the endpoint is a relay that dials the game
	TLS          bool     // the game target uses TLS (the relay's tls=1, or a wss:// direct URL)
	Mode         string   // with Relay and not TLS: what the relay is to find out (tls=auto, upgrade, ws, wss); "" is plain
	Path         string   // with Mode ws or wss: the path of the game's WebSocket
	Say          bool     // with Relay: ask the relay to say what kind of connection it made (say=1)
	Device       string   // the browser's stable device id, so a relay holds and reattaches its session
	AccessToken  string   // an authenticated player's relay token (?access_token=)
	Fresh        bool     // ask the relay for a new game connection, ending any it holds for this target
	Subprotocols []string // offered in preference order; default {"telnet.mudstandards.org", "telnet"}
}

// Name implements Transport.
func (WS) Name() string { return "ws" }

func (t WS) subprotocols() []string {
	if len(t.Subprotocols) == 0 {
		return []string{"telnet.mudstandards.org", "telnet"}
	}
	return t.Subprotocols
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
		} else if t.Mode != "" {
			q.Set("tls", t.Mode)
		}
		if t.Path != "" {
			q.Set("path", t.Path)
		}
		if t.Say {
			q.Set("say", "1")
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

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// wsEcho serves the mudstandards.org telnet subprotocol and echoes bytes; it returns the URL.
func wsEcho(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			Subprotocols: []string{"telnet.mudstandards.org", "telnet"},
		})
		if err != nil {
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		nc := websocket.NetConn(r.Context(), c, websocket.MessageBinary)
		_, _ = io.Copy(nc, nc)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "ws://" + ln.Addr().String()
}

func TestWSTransportRoundTrip(t *testing.T) {
	ws := WS{URL: wsEcho(t)}
	conn, err := ws.Dial(context.Background(), "ignored", "1")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if ws.Name() != "ws" {
		t.Fatalf("name = %q", ws.Name())
	}
	if _, err := conn.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "hello" {
		t.Fatalf("echo = %q", buf)
	}
}

func TestWSTransportRelayURL(t *testing.T) {
	ws := WS{URL: "wss://relay.waypointmu.net/telnet", Relay: true, TLS: true}
	u, err := ws.url("mud.example.org", "4201")
	if err != nil {
		t.Fatal(err)
	}
	if u != "wss://relay.waypointmu.net/telnet?host=mud.example.org&port=4201&tls=1" {
		t.Fatalf("relay url = %q", u)
	}

	ws.Fresh = true
	if u, _ := ws.url("mud.example.org", "4201"); u != "wss://relay.waypointmu.net/telnet?fresh=1&host=mud.example.org&port=4201&tls=1" {
		t.Fatalf("fresh url = %q", u)
	}

	direct := WS{URL: "wss://game.example.org:443/telnet"}
	if u, _ := direct.url("ignored", "1"); u != "wss://game.example.org:443/telnet" {
		t.Fatalf("direct url = %q", u)
	}
}

func TestWSTransportSubprotocolRequired(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.Close(websocket.StatusNormalClosure, "")
	})}
	go srv.Serve(ln)
	defer srv.Close()

	ws := WS{URL: "ws://" + ln.Addr().String()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := ws.Dial(ctx, "ignored", "1")
	if conn != nil {
		conn.Close()
	}
	if err == nil {
		t.Fatal("dial succeeded without a subprotocol")
	}
}

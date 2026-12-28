// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package route

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/waypointmu/waypointmu/net/certpin"
)

// Finding out what a port speaks, before anything of the player's is sent. A TLS or WebSocket port says nothing
// to a client that does not begin, or closes on it, so a silent connection is asked the next protocol.

// The modes of a Probe that find something out.
const (
	ModeAuto    = "auto"
	ModeUpgrade = "upgrade"
)

// Probe is one port to find out about.
type Probe struct {
	Host string
	Port int
	// Mode: "auto" (TLS first), "upgrade" (plain, asking for more only if the port stays silent), "tls", "plain",
	// "ws" or "wss" (that only).
	Mode string
	Path string // of a WebSocket address
	// Silence is how long a connection may say nothing (default 5s); Timeout bounds each dial (default 10s).
	Silence, Timeout time.Duration
	// Dial opens a connection, TLS with the caller's certificate policy or plain. first marks the attempt the
	// player asked for; the others are questions, whose progress is not news.
	Dial func(ctx context.Context, host string, port int, useTLS, first bool) (net.Conn, error)
}

// Found is an open connection, what it is, and what the game has already said on it.
type Found struct {
	Conn  net.Conn
	Kind  string
	Heard []byte
}

// BadCertificate reports a refused certificate: the end of the attempt, with nothing else tried.
func BadCertificate(err error) bool {
	if err == nil {
		return false
	}
	_, pinned := certpin.AsError(err)
	return pinned || strings.Contains(err.Error(), "failed to verify certificate")
}

// Connect opens p.
func Connect(ctx context.Context, p Probe) (Found, error) {
	if p.Silence == 0 {
		p.Silence = 5 * time.Second
	}
	if p.Timeout == 0 {
		p.Timeout = 10 * time.Second
	}
	dial := func(limit time.Duration, useTLS, first bool) (net.Conn, error) {
		c, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		return p.Dial(c, p.Host, p.Port, useTLS, first)
	}
	switch p.Mode {
	case KindTLS, KindPlain, "":
		kind := p.Mode
		if kind == "" {
			kind = KindPlain
		}
		c, err := dial(p.Timeout, kind == KindTLS, true)
		return Found{Conn: c, Kind: kind}, err
	case KindWS, KindWSS:
		c, err := p.socket(ctx, p.Mode)
		return Found{Conn: c, Kind: p.Mode}, err
	}
	// an encrypted connection that stays silent may be a secure WebSocket
	secure := func(c net.Conn) (Found, error) {
		heard := listen(c, p.Silence)
		if len(heard) == 0 {
			if w, err := p.socket(ctx, KindWSS); err == nil {
				c.Close()
				return Found{Conn: w, Kind: KindWSS}, nil
			}
		}
		return Found{Conn: c, Kind: KindTLS, Heard: heard}, nil
	}
	askedTLS := false
	if p.Mode == "auto" && !Loopback(p.Host) {
		askedTLS = true
		c, err := dial(p.Silence, true, false)
		if err == nil {
			return secure(c)
		}
		if BadCertificate(err) {
			return Found{}, err
		}
	}
	plain, err := dial(p.Timeout, false, true)
	if err != nil {
		return Found{}, err
	}
	heard := listen(plain, p.Silence)
	if len(heard) > 0 || ctx.Err() != nil {
		return Found{Conn: plain, Kind: KindPlain, Heard: heard}, nil
	}
	if !askedTLS {
		c, err := dial(p.Timeout, true, false)
		if err == nil {
			plain.Close()
			return secure(c)
		}
		if BadCertificate(err) {
			plain.Close()
			return Found{}, err
		}
	}
	if w, err := p.socket(ctx, KindWS); err == nil {
		plain.Close()
		return Found{Conn: w, Kind: KindWS}, nil
	}
	return Found{Conn: plain, Kind: KindPlain}, nil
}

// listen returns what c says within d: nothing for silence or a close (which the next read reports again). A
// read that times out leaves a TCP or TLS connection usable.
func listen(c net.Conn, d time.Duration) []byte {
	_ = c.SetReadDeadline(time.Now().Add(d))
	defer func() { _ = c.SetReadDeadline(time.Time{}) }()
	buf := make([]byte, 4096)
	n, err := c.Read(buf)
	if n == 0 && errors.Is(err, context.Canceled) {
		return nil
	}
	return buf[:n]
}

// socket opens a WebSocket over a connection made by p.Dial, so that the caller's address rules apply to it.
func (p Probe) socket(ctx context.Context, kind string) (net.Conn, error) {
	over := func(useTLS bool) func(context.Context, string, string) (net.Conn, error) {
		return func(ctx context.Context, _, _ string) (net.Conn, error) {
			return p.Dial(ctx, p.Host, p.Port, useTLS, false)
		}
	}
	tr := &http.Transport{DialContext: over(false), DialTLSContext: over(true), DisableKeepAlives: true}
	path := p.Path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	subs := []string{"telnet.mudstandards.org", "telnet"}
	c, _, err := websocket.Dial(ctx, kind+"://"+net.JoinHostPort(p.Host, strconv.Itoa(p.Port))+path,
		&websocket.DialOptions{Subprotocols: subs, HTTPClient: &http.Client{Transport: tr}})
	if err != nil {
		return nil, err
	}
	if c.Subprotocol() == "" {
		c.Close(websocket.StatusPolicyViolation, "no subprotocol chosen")
		return nil, errors.New("route: the server chose no subprotocol")
	}
	c.SetReadLimit(-1)
	return websocket.NetConn(context.Background(), c, websocket.MessageBinary), nil
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js

package net

// WS over the browser's WebSocket, called directly: the library the other builds use brings
// net/http, crypto/tls and x509 with it. The connection behaves as theirs does: binary messages
// read as one stream, a normal or going-away close is the end of it (io.EOF).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"syscall/js"
	"time"
)

// Dial connects and returns the byte stream. The server must choose one of the subprotocols
// asked for; a server that chooses none is refused.
func (t WS) Dial(ctx context.Context, host, port string) (net.Conn, error) {
	u, err := t.url(host, port)
	if err != nil {
		return nil, err
	}
	subs := t.subprotocols()
	c, err := dialWebSocket(ctx, u, subs)
	if err != nil {
		return nil, fmt.Errorf("net: %s: failed to WebSocket dial %q: %w", u, u, err)
	}
	if c.ws.Get("protocol").String() == "" {
		c.close(1008, "no subprotocol chosen")
		return nil, fmt.Errorf("net: %s: the server chose no subprotocol", u)
	}
	return c, nil
}

// wsConn is a WebSocket as a net.Conn. The browser's events only queue and signal; they never
// wait.
type wsConn struct {
	ws      js.Value
	opened  chan struct{} // closed when the connection opens
	changed chan struct{} // something for a waiting Read: a message, the end or a deadline

	mu      sync.Mutex
	queue   [][]byte // messages not yet read
	err     error    // why the connection ended; nil while it lasts
	local   bool     // this side closed it
	expired bool     // the read deadline has passed
	wexpire time.Time
	timer   *time.Timer
}

func dialWebSocket(ctx context.Context, u string, subs []string) (c *wsConn, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c = &wsConn{opened: make(chan struct{}), changed: make(chan struct{}, 1)}
	defer func() { // a URL or subprotocol the browser refuses, or a page policy's refusal, is thrown
		if r := recover(); r != nil {
			c, err = nil, fmt.Errorf("%v", r)
		}
	}()
	protocols := make([]any, len(subs))
	for i, s := range subs {
		protocols[i] = s
	}
	c.ws = js.Global().Get("WebSocket").New(u, protocols)
	c.ws.Set("binaryType", "arraybuffer")
	c.listen()
	select {
	case <-ctx.Done():
		c.close(1000, "dial timed out")
		return nil, ctx.Err()
	case <-c.opened:
		return c, nil
	case <-c.changed: // ended before it opened (nothing is read before)
		select {
		case <-c.opened: // it opened and something came at once
			c.signal()
			return c, nil
		default:
			return nil, net.ErrClosed
		}
	}
}

func (c *wsConn) signal() {
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

func (c *wsConn) listen() {
	var open, failed, message, closed js.Func
	open = js.FuncOf(func(js.Value, []js.Value) any {
		close(c.opened)
		return nil
	})
	failed = js.FuncOf(func(js.Value, []js.Value) any {
		// A connection that fails before it opens: "close" follows, but not from every runtime
		// (node says only "error" of a subprotocol mismatch). Later the close event says why.
		select {
		case <-c.opened:
		default:
			c.end(net.ErrClosed)
		}
		return nil
	})
	message = js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := args[0].Get("data")
		c.mu.Lock()
		if data.Type() == js.TypeString {
			c.mu.Unlock()
			if c.end(errors.New("unexpected frame type read (expected MessageBinary): MessageText")) {
				c.ws.Call("close", 1000) // 1003 is not a code a page may send
			}
			return nil
		}
		if c.err == nil {
			a := js.Global().Get("Uint8Array").New(data)
			b := make([]byte, a.Get("byteLength").Int())
			js.CopyBytesToGo(b, a)
			if len(b) > 0 {
				c.queue = append(c.queue, b)
			}
		}
		c.mu.Unlock()
		c.signal()
		return nil
	})
	closed = js.FuncOf(func(_ js.Value, args []js.Value) any {
		// the last event of a WebSocket
		code, reason := args[0].Get("code").Int(), args[0].Get("reason").String()
		var why error = io.EOF
		if code != 1000 && code != 1001 {
			why = fmt.Errorf("WebSocket closed: status = %d and reason = %q", code, reason)
		}
		c.end(why)
		open.Release()
		failed.Release()
		message.Release()
		closed.Release()
		return nil
	})
	c.ws.Call("addEventListener", "open", open)
	c.ws.Call("addEventListener", "error", failed)
	c.ws.Call("addEventListener", "message", message)
	c.ws.Call("addEventListener", "close", closed)
}

// end records why the connection ended (the first reason stands).
func (c *wsConn) end(why error) bool {
	c.mu.Lock()
	first := c.err == nil
	if first {
		c.err = why
	}
	c.mu.Unlock()
	c.signal()
	return first
}

// Read gives what has arrived before it says that the connection ended.
func (c *wsConn) Read(p []byte) (int, error) {
	for {
		c.mu.Lock()
		switch {
		case c.local:
			c.mu.Unlock()
			c.signal()
			return 0, fmt.Errorf("failed to read: %w", net.ErrClosed)
		case c.expired:
			c.mu.Unlock()
			c.signal()
			return 0, fmt.Errorf("failed to read: %w", context.DeadlineExceeded)
		case len(c.queue) > 0:
			n := copy(p, c.queue[0])
			if c.queue[0] = c.queue[0][n:]; len(c.queue[0]) == 0 {
				c.queue[0] = nil
				c.queue = c.queue[1:]
			}
			c.mu.Unlock()
			return n, nil
		case c.err != nil:
			err := c.err
			c.mu.Unlock()
			c.signal()
			if err != io.EOF {
				err = fmt.Errorf("failed to read: %w", err)
			}
			return 0, err
		}
		c.mu.Unlock()
		<-c.changed
	}
}

// Write sends p as one binary message; the browser queues it.
func (c *wsConn) Write(p []byte) (n int, err error) {
	c.mu.Lock()
	ended := c.err != nil || c.local
	late := !c.wexpire.IsZero() && !time.Now().Before(c.wexpire)
	c.mu.Unlock()
	switch {
	case late:
		return 0, fmt.Errorf("failed to write: %w", context.DeadlineExceeded)
	case ended || c.ws.Get("readyState").Int() != 1:
		return 0, fmt.Errorf("failed to write: %w", net.ErrClosed)
	}
	defer func() {
		if r := recover(); r != nil {
			n, err = 0, fmt.Errorf("failed to write: %v", r)
		}
	}()
	b := js.Global().Get("Uint8Array").New(len(p))
	js.CopyBytesToJS(b, p)
	c.ws.Call("send", b)
	return len(p), nil
}

// close starts the closing handshake and does not wait for the other side.
func (c *wsConn) close(code int, reason string) (err error) {
	c.mu.Lock()
	if c.local {
		c.mu.Unlock()
		return nil
	}
	c.local, c.queue = true, nil
	if c.timer != nil {
		c.timer.Stop()
	}
	c.mu.Unlock()
	c.signal()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("failed to close WebSocket: %v", r)
		}
	}()
	c.ws.Call("close", code, reason)
	return nil
}

func (c *wsConn) Close() error { return c.close(1000, "") }

func (c *wsConn) LocalAddr() net.Addr  { return wsAddr{} }
func (c *wsConn) RemoteAddr() net.Addr { return wsAddr{} }

func (c *wsConn) SetDeadline(t time.Time) error {
	_ = c.SetWriteDeadline(t)
	return c.SetReadDeadline(t)
}

func (c *wsConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wexpire = t
	return nil
}

// SetReadDeadline ends a waiting Read at t; the connection stays.
func (c *wsConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.expired = !t.IsZero() && time.Until(t) <= 0
	if c.expired {
		c.signal()
	} else if !t.IsZero() {
		var timer *time.Timer
		timer = time.AfterFunc(time.Until(t), func() {
			c.mu.Lock()
			if c.timer == timer {
				c.expired = true
			}
			c.mu.Unlock()
			c.signal()
		})
		c.timer = timer
	}
	return nil
}

// wsAddr stands for the addresses, which a page is not told.
type wsAddr struct{}

func (wsAddr) Network() string { return "websocket" }
func (wsAddr) String() string  { return "websocket/unknown-addr" }

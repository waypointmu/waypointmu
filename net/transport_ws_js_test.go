// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package net_test

// The browser's WebSocket transport, run under node (which has a WebSocket of its own):
//
//	GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" -run WSJS ./net

import (
	"context"
	"errors"
	"io"
	"strings"
	"syscall/js"
	"testing"
	"time"

	gnet "github.com/waypointmu/waypointmu/net"
)

// wsServer is just enough of a WebSocket server for short messages; the path says what it does.
const wsServer = `(() => new Promise((ready) => {
  const sockets = [];
  const server = require('http').createServer();
  const frame = (op, data) => Buffer.concat([Buffer.from([0x80 | op, data.length]), data]);
  // a server closes the socket after its close frame; a WebSocket says "close" once it has
  const bye = (s, code, why) => { const b = Buffer.alloc(2); b.writeUInt16BE(code); s.end(frame(8, Buffer.concat([b, Buffer.from(why)]))); };
  server.on('upgrade', (req, s) => {
    sockets.push(s);
    s.on('error', () => {});
    if (req.url === '/hang') return;
    if (req.url === '/refuse') return s.end('HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n');
    const accept = require('crypto').createHash('sha1').update(req.headers['sec-websocket-key'] + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11').digest('base64');
    const sub = req.url === '/nosub' ? '' : 'Sec-WebSocket-Protocol: telnet\r\n';
    s.write('HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ' + accept + '\r\n' + sub + '\r\n');
    if (req.url === '/bye') { s.write(frame(2, Buffer.from('hello'))); bye(s, 1000, ''); }
    if (req.url === '/taken') bye(s, 4001, 'opened in another window');
    if (req.url === '/text') s.write(frame(1, Buffer.from('words')));
    s.on('data', (d) => {
      if (req.url !== '/echo' || (d[0] & 0x0f) !== 2) return;
      const n = d[1] & 0x7f, mask = d.subarray(2, 6), body = Buffer.from(d.subarray(6, 6 + n));
      for (let i = 0; i < n; i++) body[i] ^= mask[i % 4];
      s.write(frame(2, body));
    });
  });
  server.listen(0, '127.0.0.1', () => {
    globalThis.wsTestStop = () => { sockets.forEach((s) => s.destroy()); server.close(); };
    ready(String(server.address().port));
  });
}))()`

func startWS(t *testing.T) string {
	t.Helper()
	if js.Global().Get("require").IsUndefined() || js.Global().Get("WebSocket").IsUndefined() {
		t.Skip("needs node 22 or later")
	}
	port := make(chan string, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any { port <- a[0].String(); return nil })
	t.Cleanup(ok.Release)
	js.Global().Call("eval", wsServer).Call("then", ok)
	p := <-port
	t.Cleanup(func() { js.Global().Call("wsTestStop") })
	return "ws://127.0.0.1:" + p
}

func TestWSJS(t *testing.T) {
	base := startWS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dial := func(path string) (io.ReadWriteCloser, error) {
		return gnet.WS{URL: base + path}.Dial(ctx, "game", "4201")
	}

	t.Run("echo, deadline and close", func(t *testing.T) {
		c, err := gnet.WS{URL: base + "/echo"}.Dial(ctx, "game", "4201")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("look\r\n")); err != nil {
			t.Fatal(err)
		}
		var got []byte
		for b := make([]byte, 4); len(got) < 6; {
			n, err := c.Read(b)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, b[:n]...)
		}
		if string(got) != "look\r\n" {
			t.Fatalf("read %q", got)
		}
		_ = c.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
		if _, err := c.Read(make([]byte, 4)); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline: %v", err)
		}
		_ = c.SetReadDeadline(time.Time{})
		done := make(chan error, 1)
		go func() { _, err := c.Read(make([]byte, 4)); done <- err }()
		time.Sleep(20 * time.Millisecond)
		c.Close()
		if err := <-done; err == nil || errors.Is(err, io.EOF) {
			t.Fatalf("read after close: %v", err)
		}
		if _, err := c.Write([]byte("x")); err == nil {
			t.Fatal("wrote after close")
		}
	})

	t.Run("what was sent is read before a normal close ends it", func(t *testing.T) {
		c, err := dial("/bye")
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
		b, err := io.ReadAll(c)
		if err != nil || string(b) != "hello" {
			t.Fatalf("%q, %v", b, err)
		}
	})

	for path, want := range map[string]string{"/taken": `status = 4001 and reason = "opened in another window"`, "/text": "expected MessageBinary"} {
		t.Run(path[1:], func(t *testing.T) {
			c, err := dial(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Read(make([]byte, 8)); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%v", err)
			}
		})
	}

	for _, path := range []string{"/nosub", "/refuse"} {
		t.Run(path[1:], func(t *testing.T) {
			if _, err := dial(path); err == nil {
				t.Fatal("connected")
			}
		})
	}

	t.Run("dial given up", func(t *testing.T) {
		short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
		defer stop()
		_, err := gnet.WS{URL: base + "/hang"}.Dial(short, "game", "4201")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%v", err)
		}
	})
}

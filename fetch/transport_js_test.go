// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package fetch

// The browser's transport, run under node (which has a fetch() of its own):
//
//	GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./fetch

import (
	"context"
	"errors"
	"syscall/js"
	"testing"
	"time"
)

const httpServer = `(() => new Promise((ready) => {
  const server = require('http').createServer((req, res) => {
    if (req.url === '/slow') return;
    if (req.url === '/redirect') { res.writeHead(302, { Location: '/ok' }); return res.end(); }
    if (req.url === '/missing') { res.writeHead(404); return res.end('no'); }
    if (req.url === '/gzip') {
      const b = require('zlib').gzipSync('squeezed '.repeat(100));
      res.writeHead(200, { 'Content-Encoding': 'gzip', 'Content-Length': b.length });
      return res.end(b);
    }
    if (req.url === '/echo') {
      const got = [];
      req.on('data', (d) => got.push(d));
      return req.on('end', () => {
        res.writeHead(201, { 'X-Method': req.method, 'X-Sent': req.headers['x-one'] || '' });
        res.end(Buffer.concat(got));
      });
    }
    res.writeHead(200, { 'Content-Type': 'text/plain', 'Content-Length': 5 });
    res.end('hello');
  });
  server.listen(0, '127.0.0.1', () => {
    globalThis.httpTestStop = () => { server.closeAllConnections(); server.close(); };
    ready(String(server.address().port));
  });
}))()`

func TestBrowserFetch(t *testing.T) {
	if js.Global().Get("require").IsUndefined() || js.Global().Get("fetch").IsUndefined() {
		t.Skip("needs node 18 or later")
	}
	port := make(chan string, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any { port <- a[0].String(); return nil })
	defer ok.Release()
	js.Global().Call("eval", httpServer).Call("then", ok)
	base := "http://127.0.0.1:" + <-port
	defer js.Global().Call("httpTestStop")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl := New(Config{AllowHTTP: true, UserAgent: "test"})

	for path, want := range map[string]int{"/ok": 5, "/redirect": 5, "/gzip": 900} {
		r, err := cl.Get(ctx, base+path, Options{})
		if err != nil || len(r.Body) != want {
			t.Errorf("%s: %d bytes, %v", path, len(r.Body), err)
		}
	}
	if _, err := cl.Get(ctx, base+"/missing", Options{}); !errors.Is(err, ErrStatus) {
		t.Errorf("404: %v", err)
	}
	if _, err := cl.Get(ctx, base+"/ok", Options{SHA256: "00"}); !errors.Is(err, ErrHash) {
		t.Errorf("hash: %v", err)
	}
	if _, err := cl.Get(ctx, base+"/ok", Options{MaxSize: 3}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("size: %v", err)
	}
	if _, err := New(Config{}).Get(ctx, base+"/ok", Options{}); !errors.Is(err, ErrHTTP) {
		t.Errorf("http: %v", err)
	}

	var last Progress
	res, err := cl.Do(ctx, Request{Method: "PATCH", URL: base + "/echo", Header: map[string]string{"x-one": "1"}, Body: []byte("sent")},
		func(p Progress) { last = p })
	if err != nil || res.Status != 201 || string(res.Body) != "sent" || last.Got != 4 || last.Total != 4 {
		t.Errorf("do: %d %q %+v %v", res.Status, res.Body, last, err)
	}
	head := map[string]string{}
	for _, h := range res.Headers {
		head[h.Name] = h.Value
	}
	if head["X-Method"] != "PATCH" || head["X-Sent"] != "1" || res.Reason != "Created" {
		t.Errorf("headers: %v %q", head, res.Reason)
	}

	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err := cl.Do(short, Request{URL: base + "/slow"}, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("slow: %v", err)
	}
	if _, err := cl.Do(ctx, Request{URL: base + "/ok", Header: map[string]string{"bad name": "x"}}, nil); err == nil {
		t.Error("a header fetch() refuses was sent")
	}
	if _, err := cl.Do(ctx, Request{URL: "http://127.0.0.1:1/"}, nil); err == nil {
		t.Error("nothing listens there")
	}
}

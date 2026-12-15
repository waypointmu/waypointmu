// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js

// Package jsfetch is HTTP in a browser build: the page's fetch() called directly, so that the
// program does not carry net/http, crypto/tls and x509 (about 3 MB of code). The browser checks
// certificates, follows redirects and decodes compressed bodies itself.
package jsfetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"
)

// Request is one request.
type Request struct {
	Method string // "" = GET
	URL    string
	Header map[string]string
	Body   []byte
	// Redirect is fetch()'s redirect mode: "" = "follow", "error" refuses one.
	Redirect string
}

// Response is the answer's head; Body streams the rest and must be closed.
type Response struct {
	URL        string // the address the answer came from
	Redirected bool
	Status     int
	StatusText string              // the server's reason phrase; "" over HTTP/2
	Header     map[string][]string // names in canonical form
	// ContentLength is the length of Body, -1 when it is not known.
	ContentLength int64
	Body          io.ReadCloser
}

// Do sends req. Cancelling ctx ends the request and the reading of its body. A request that brings
// no answer is a *url.Error, as net/http gives. It must not be called inside a js.Func callback.
func Do(ctx context.Context, req Request) (res *Response, err error) {
	method := req.Method
	if method == "" {
		method = "GET"
	}
	failed := func(e error) error {
		if ce := ctx.Err(); ce != nil {
			e = ce
		}
		op := method[:1] + strings.ToLower(method[1:])
		return &url.Error{Op: op, URL: redacted(req.URL), Err: e}
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, failed(fmt.Errorf("unsupported protocol scheme %q", u.Scheme))
	}
	if err := ctx.Err(); err != nil {
		return nil, failed(err)
	}
	abort := js.Global().Get("AbortController").New()
	stop := context.AfterFunc(ctx, func() { abort.Call("abort") })
	defer func() {
		if res == nil {
			stop()
		}
	}()
	defer func() { // a method, header or body fetch() refuses is thrown, not returned
		if r := recover(); r != nil {
			res, err = nil, failed(fmt.Errorf("%v", r))
		}
	}()
	opt := js.Global().Get("Object").New()
	opt.Set("method", method)
	opt.Set("credentials", "same-origin")
	opt.Set("signal", abort.Get("signal"))
	if req.Redirect != "" {
		opt.Set("redirect", req.Redirect)
	}
	headers := js.Global().Get("Headers").New()
	for k, v := range req.Header {
		headers.Call("append", k, v)
	}
	opt.Set("headers", headers)
	if len(req.Body) > 0 {
		b := js.Global().Get("Uint8Array").New(len(req.Body))
		js.CopyBytesToJS(b, req.Body)
		opt.Set("body", b)
	}
	r, err := await(js.Global().Call("fetch", u.String(), opt))
	if err != nil {
		return nil, failed(err)
	}
	out := &Response{
		URL:           r.Get("url").String(),
		Redirected:    r.Get("redirected").Bool(),
		Status:        r.Get("status").Int(),
		StatusText:    r.Get("statusText").String(),
		Header:        map[string][]string{},
		ContentLength: -1,
	}
	if out.URL == "" {
		out.URL = u.String()
	}
	for it := r.Get("headers").Call("entries"); ; {
		n := it.Call("next")
		if n.Get("done").Bool() {
			break
		}
		pair := n.Get("value")
		k := textproto.CanonicalMIMEHeaderKey(pair.Index(0).String())
		out.Header[k] = append(out.Header[k], pair.Index(1).String())
	}
	if len(out.Header["Content-Encoding"]) > 0 {
		// the body is already decoded: neither header describes it
		delete(out.Header, "Content-Encoding")
		delete(out.Header, "Content-Length")
	} else if v := out.Header["Content-Length"]; len(v) > 0 {
		if n, err := strconv.ParseInt(v[0], 10, 64); err == nil && n >= 0 {
			out.ContentLength = n
		}
	}
	b := &body{ctx: ctx, abort: abort, stop: stop}
	if s := r.Get("body"); !s.IsNull() && !s.IsUndefined() {
		b.reader = s.Call("getReader")
	} else {
		b.err = io.EOF
	}
	out.Body = b
	return out, nil
}

func redacted(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Redacted()
	}
	return raw
}

type body struct {
	ctx     context.Context
	abort   js.Value
	stop    func() bool
	reader  js.Value
	pending []byte
	err     error // sticky
}

func (b *body) Read(p []byte) (int, error) {
	for len(b.pending) == 0 {
		if b.err != nil {
			return 0, b.err
		}
		chunk, err := await(b.reader.Call("read"))
		switch {
		case err != nil:
			if ce := b.ctx.Err(); ce != nil {
				err = ce
			}
			b.err = err
		case chunk.Get("done").Bool():
			b.err = io.EOF
		default:
			v := chunk.Get("value")
			b.pending = make([]byte, v.Get("byteLength").Int())
			js.CopyBytesToGo(b.pending, v)
		}
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	return n, nil
}

// Close drops what was not read.
func (b *body) Close() error {
	b.stop()
	if b.err != io.EOF {
		b.abort.Call("abort")
	}
	if b.err == nil || b.err == io.EOF {
		b.err, b.pending = errors.New("jsfetch: the body is closed"), nil
	}
	return nil
}

// await waits for a promise.
func await(p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any {
		ch <- result{v: a[0]}
		return nil
	})
	defer ok.Release()
	bad := js.FuncOf(func(_ js.Value, a []js.Value) any {
		msg := js.Global().Call("String", a[0]).String()
		if c := a[0].Get("cause"); c.Type() == js.TypeObject {
			msg += ": " + js.Global().Call("String", c).String()
		}
		ch <- result{err: errors.New("fetch() failed: " + msg)}
		return nil
	})
	defer bad.Release()
	p.Call("then", ok, bad)
	r := <-ch
	return r.v, r.err
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
)

// A browser build carries no net/http and no transport of its own: the program that builds it
// registers one. The browser keeps the cookies and follows the redirects (its own limit, not
// MaxRedirects), so neither can be supplied or counted here: what is checked is the address the
// request ended at.
type (
	HTTPClient = *struct{}
	CookieJar  = *struct{}
)

type platform struct{}

func (cl *Client) setup() {}

// TransportRequest is one request for the registered Transport.
type TransportRequest struct {
	Method string
	URL    string
	Header map[string]string
	Body   []byte
	// NoRedirect: the transport must fail a redirect, not follow it.
	NoRedirect bool
}

// TransportResponse is the answer's head; Body streams the rest and must be closed.
type TransportResponse struct {
	URL           string // the address the answer came from
	Redirected    bool
	Status        int
	StatusText    string
	Header        map[string][]string // names in canonical form
	ContentLength int64               // of Body; -1 when it is not known
	Body          io.ReadCloser
}

// Transport sends one request and checks the server's certificate. Cancelling ctx ends the request
// and the reading of its body.
type Transport func(ctx context.Context, req TransportRequest) (*TransportResponse, error)

// ErrNoTransport: nothing was registered.
var ErrNoTransport = errors.New("fetch: HTTP is not available on this platform")

var transport Transport

// RegisterTransport sets the program's transport, once, before the first request.
func RegisterTransport(t Transport) {
	if transport != nil {
		panic("fetch: a transport is already registered")
	}
	transport = t
}

// RoundTrip sends req with the registered transport. It applies none of a Client's rules: the
// caller checks the scheme and where a redirect ended.
func RoundTrip(ctx context.Context, req TransportRequest) (*TransportResponse, error) {
	if transport == nil {
		return nil, ErrNoTransport
	}
	return transport(ctx, req)
}

func (cl *Client) roundTrip(ctx context.Context, method string, u *url.URL, header []Header, body []byte) (*reply, error) {
	h := map[string]string{}
	for _, x := range header {
		h[textproto.CanonicalMIMEHeaderKey(x.Name)] = x.Value
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	res, err := RoundTrip(ctx, TransportRequest{Method: method, URL: u.String(), Header: h, Body: body})
	if err != nil {
		cancel()
		return nil, err
	}
	out := &reply{
		url: res.URL, status: res.Status, reason: res.StatusText,
		statusLine: strings.TrimSpace(strconv.Itoa(res.Status) + " " + res.StatusText),
		header:     res.Header, contentLength: res.ContentLength,
		body: cancelBody{res.Body, cancel},
		// Set-Cookie is not shown to a page
		cookies: func() map[string]string { return map[string]string{} },
	}
	if res.Redirected {
		to, err := url.Parse(res.URL)
		if err == nil {
			err = cl.checkURL(to)
		}
		if err == nil && u.Scheme == "https" && to.Scheme == "http" {
			err = fmt.Errorf("%w: redirect from https to http", ErrScheme)
		}
		if err != nil {
			out.body.Close()
			return nil, err
		}
	}
	return out, nil
}

// cancelBody ends the request's timer with its body.
type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cancelBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

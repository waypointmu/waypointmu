// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package fetch

import (
	"context"
	"fmt"
	"io"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/internal/jsfetch"
)

// A browser build fetches with the page's fetch() and carries no net/http. The browser keeps the
// cookies and follows the redirects (its own limit, not MaxRedirects), so neither can be supplied
// or counted here: what is checked is the address the request ended at.
type (
	HTTPClient = *struct{}
	CookieJar  = *struct{}
)

type platform struct{}

func (cl *Client) setup() {}

func (cl *Client) roundTrip(ctx context.Context, method string, u *url.URL, header []Header, body []byte) (*reply, error) {
	h := map[string]string{}
	for _, x := range header {
		h[textproto.CanonicalMIMEHeaderKey(x.Name)] = x.Value
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	res, err := jsfetch.Do(ctx, jsfetch.Request{Method: method, URL: u.String(), Header: h, Body: body})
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

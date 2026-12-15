// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package fetch

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// HTTPClient and CookieJar are net/http's. A browser build (transport_js.go) has neither: the
// browser holds the connections and the cookies itself.
type (
	HTTPClient = *http.Client
	CookieJar  = http.CookieJar
)

type platform struct{ http *http.Client }

func (cl *Client) setup() {
	hc := &http.Client{Timeout: DefaultTimeout}
	if cl.c.HTTP != nil {
		cp := *cl.c.HTTP
		hc = &cp
	}
	if cl.c.Jar != nil {
		hc.Jar = cl.c.Jar
	}
	cl.http = hc
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > cl.c.MaxRedirects {
			return ErrRedirects
		}
		if err := cl.checkURL(req.URL); err != nil {
			return err
		}
		if req.URL.Scheme == "http" && via[0].URL.Scheme == "https" {
			return fmt.Errorf("%w: redirect from https to http", ErrScheme)
		}
		return nil
	}
}

// roundTrip sends one request; header is set in order. body nil sends none.
func (cl *Client) roundTrip(ctx context.Context, method string, u *url.URL, header []Header, body []byte) (*reply, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), r)
	if err != nil {
		return nil, err
	}
	for _, h := range header {
		req.Header.Set(h.Name, h.Value)
	}
	resp, err := cl.http.Do(req)
	if err != nil {
		return nil, err
	}
	return &reply{
		url: resp.Request.URL.String(), status: resp.StatusCode, statusLine: resp.Status, reason: reason(resp),
		header: resp.Header, contentLength: resp.ContentLength, body: resp.Body,
		cookies: func() map[string]string { return cl.cookies(resp) },
	}, nil
}

// reason is the status line's reason phrase ("404 Not Found" -> "Not Found").
func reason(resp *http.Response) string {
	_, r, _ := strings.Cut(resp.Status, " ")
	if resp.ProtoMajor >= 2 && r == http.StatusText(resp.StatusCode) {
		return "" // Go fills it in for HTTP/2, which has none
	}
	return r
}

func (cl *Client) cookies(resp *http.Response) map[string]string {
	out := map[string]string{}
	var cs []*http.Cookie
	if cl.http.Jar != nil {
		cs = cl.http.Jar.Cookies(resp.Request.URL)
	} else {
		cs = resp.Cookies()
	}
	for _, c := range cs {
		out[c.Name] = c.Value
	}
	return out
}

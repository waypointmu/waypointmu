// SPDX-License-Identifier: GPL-3.0-or-later

package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// Request is a script's HTTP request: any method, its headers and body. The same rules as Get
// apply: https (http only where the client allows it), at most MaxRedirects redirects and never
// from https to http, the body read up to the size cap.
type Request struct {
	Method string // "" = GET; any token ("REPORT", "PATCH") is sent as given
	URL    string
	Header map[string]string // sent as given (User-Agent replaces the client's)
	Body   []byte
	// MaxSize caps the response body; 0 = the client's MaxSize.
	MaxSize int64
}

// Header is one response header, in the order the server sent it.
type Header struct{ Name, Value string }

// Response is what came back. A response with any status is a Response (a 404 is not an error
// from Do); Status is 0 when no response arrived (the error says why).
type Response struct {
	URL     string // the final URL, after redirects
	Status  int
	Reason  string // the reason phrase ("Not Found"); "" when the server sent none (HTTP/2)
	Headers []Header
	// Cookies are the cookies the client holds for URL after the response (its jar, when it has
	// one; else those the response set), by name.
	Cookies map[string]string
	Body    []byte
}

// OK reports a 2xx status.
func (r Response) OK() bool { return r.Status >= 200 && r.Status < 300 }

// Progress is how much of a response body has arrived; Total is -1 when the server did not say.
type Progress struct{ Got, Total int64 }

// ErrMethod is a method that is not an HTTP token.
var ErrMethod = errors.New("fetch: invalid method")

// Do sends req. progress (nil for none) is called on the calling goroutine as the body arrives
// (Total -1 while the length is unknown; the last call has Total equal to Got). Errors are the request's failure (scheme, redirects, transport, size cap);
// an HTTP error status is a Response, not an error.
func (cl *Client) Do(ctx context.Context, req Request, progress func(Progress)) (Response, error) {
	u, err := url.Parse(req.URL)
	if err != nil {
		return Response{URL: req.URL}, err
	}
	if err := cl.checkURL(u); err != nil {
		return Response{URL: req.URL}, err
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	if !validMethod(method) {
		return Response{URL: req.URL}, fmt.Errorf("%w %q", ErrMethod, method)
	}
	max := req.MaxSize
	if max <= 0 {
		max = cl.c.MaxSize
	}
	var body io.Reader
	if req.Body != nil {
		body = bytes.NewReader(req.Body)
	}
	hr, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return Response{URL: req.URL}, err
	}
	if cl.c.UserAgent != "" {
		hr.Header.Set("User-Agent", cl.c.UserAgent)
	}
	for k, v := range req.Header {
		hr.Header.Set(k, v)
	}
	resp, err := cl.http.Do(hr)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil {
			for _, e := range []error{ErrRedirects, ErrHTTP, ErrScheme} {
				if errors.Is(ue.Err, e) {
					return Response{URL: req.URL}, ue.Err
				}
			}
			err = ue.Err
		}
		return Response{URL: req.URL}, err
	}
	defer resp.Body.Close()
	out := Response{URL: resp.Request.URL.String(), Status: resp.StatusCode, Reason: reason(resp)}
	out.Headers = headers(resp.Header)
	out.Cookies = cl.cookies(resp)
	if resp.ContentLength > max {
		return out, ErrTooLarge
	}
	total := resp.ContentLength
	if total < 0 {
		total = -1
	}
	var buf bytes.Buffer
	chunk := make([]byte, 32<<10)
	lr := io.LimitReader(resp.Body, max+1)
	for {
		n, rerr := lr.Read(chunk)
		if n > 0 {
			buf.Write(chunk[:n])
			if int64(buf.Len()) > max {
				return out, ErrTooLarge
			}
			if progress != nil {
				progress(Progress{Got: int64(buf.Len()), Total: total})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return out, rerr
		}
	}
	if progress != nil && (total < 0 || buf.Len() == 0) {
		// the end: the whole body is known now
		progress(Progress{Got: int64(buf.Len()), Total: int64(buf.Len())})
	}
	out.Body = buf.Bytes()
	return out, nil
}

// reason is the status line's reason phrase ("404 Not Found" -> "Not Found").
func reason(resp *http.Response) string {
	_, r, _ := strings.Cut(resp.Status, " ")
	if resp.ProtoMajor >= 2 && r == http.StatusText(resp.StatusCode) {
		return "" // Go fills it in for HTTP/2, which has none
	}
	return r
}

// headers lists the response headers, names in canonical form, sorted (Go keeps no wire order).
func headers(h http.Header) []Header {
	var out []Header
	for k, vs := range h {
		out = append(out, Header{k, strings.Join(vs, ", ")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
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

// validMethod: an HTTP token (RFC 9110 5.6.2).
func validMethod(m string) bool {
	if m == "" {
		return false
	}
	for _, r := range m {
		if r > 0x7e || r <= 0x20 || strings.ContainsRune(`"(),/:;<=>?@[\]{}`, r) {
			return false
		}
	}
	return true
}

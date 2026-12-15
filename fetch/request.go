// SPDX-License-Identifier: GPL-3.0-or-later

package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
		method = "GET"
	}
	if !validMethod(method) {
		return Response{URL: req.URL}, fmt.Errorf("%w %q", ErrMethod, method)
	}
	max := req.MaxSize
	if max <= 0 {
		max = cl.c.MaxSize
	}
	var header []Header
	if cl.c.UserAgent != "" {
		header = append(header, Header{"User-Agent", cl.c.UserAgent})
	}
	for k, v := range req.Header {
		header = append(header, Header{k, v})
	}
	resp, err := cl.roundTrip(ctx, method, u, header, req.Body)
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
	defer resp.body.Close()
	out := Response{URL: resp.url, Status: resp.status, Reason: resp.reason}
	out.Headers = headers(resp.header)
	out.Cookies = resp.cookies()
	if resp.contentLength > max {
		return out, ErrTooLarge
	}
	total := resp.contentLength
	if total < 0 {
		total = -1
	}
	var buf bytes.Buffer
	chunk := make([]byte, 32<<10)
	lr := io.LimitReader(resp.body, max+1)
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

// headers lists the response headers, names in canonical form, sorted (Go keeps no wire order).
func headers(h map[string][]string) []Header {
	var out []Header
	for k, vs := range h {
		out = append(out, Header{k, strings.Join(vs, ", ")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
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

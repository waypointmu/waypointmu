// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package engine

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/tfe"
)

// oneHost refuses a request to any other host than the one the script was allowed: a redirect
// elsewhere is stopped before it is made.
type oneHost struct {
	host string
	next http.RoundTripper
}

func (o oneHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.EqualFold(r.URL.Hostname(), o.host) {
		return nil, fmt.Errorf("refused: a redirect to %s", r.URL.Hostname())
	}
	next := o.next
	if next == nil {
		next = http.DefaultTransport
	}
	return next.RoundTrip(r)
}

func (e *Engine) scriptHTTP(r tfe.OpRequest) error {
	m, err := opOptions(r.Options, "method", "headers", "body")
	if err != nil {
		return err
	}
	req := fetch.Request{URL: r.URL, Header: map[string]string{}}
	req.Method, _ = m["method"].(string)
	if body, ok := m["body"].(string); ok {
		req.Body = []byte(body)
	}
	if h, ok := m["headers"].(map[string]any); ok {
		for k, v := range h {
			req.Header[k] = fmt.Sprint(v)
		}
	}
	req.MaxSize = 5 << 20
	first, err := http.NewRequest(http.MethodGet, r.URL, nil)
	if err != nil {
		return err
	}
	base := e.webClient(fetch.DefaultTimeout)
	hc := *base
	hc.Transport = oneHost{first.URL.Hostname(), base.Transport}
	p := e.speechPrincipal(r.World, "")
	cl := fetch.New(fetch.Config{CacheDir: filepath.Join(e.data, "cache", "fetch"), AllowHTTP: e.allowHTTP(p),
		UserAgent: WireName + "/" + e.o.Version, HTTP: &hc})
	ctx, stop := context.WithCancel(context.Background())
	if r.Timeout > 0 {
		ctx, stop = context.WithTimeout(context.Background(), r.Timeout)
	}
	if e.opCancel == nil {
		e.opCancel = map[int]func(){}
	}
	e.opCancel[r.ID] = stop
	core.Async(e.loop, srcEngine, func(context.Context) (fetch.Response, error) {
		defer stop()
		return cl.Do(ctx, req, nil)
	}, func(res fetch.Response, err error) {
		if err != nil {
			reason := "error"
			if ctx.Err() == context.DeadlineExceeded {
				reason = "timeout"
			}
			e.endOp(r.ID, reason, err.Error())
			return
		}
		h := map[string]any{}
		for _, x := range res.Headers {
			h[x.Name] = x.Value
		}
		e.endOp(r.ID, "", map[string]any{"status": int64(res.Status), "headers": h, "body": string(res.Body)})
	})
	return nil
}

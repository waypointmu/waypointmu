// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mpkg

// The downloads of offered packages over net/http; a browser build has http_js.go.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"

	"github.com/waypointmu/waypointmu/fetch"
)

// httpClient is what a caller of FetchOffer supplies (nil for a default).
type httpClient = http.Client

func offerClient(o gmcpkg.HTTPOptions) *httpClient { return o.Client }

// FetchOfferVia is FetchOffer with an http.Client, for callers that are not themselves built for the
// browser (a browser build has none to give).
func FetchOfferVia(ctx context.Context, c *http.Client, gameHost string, o gmcpkg.Offer) ([]byte, bool, error) {
	return FetchOffer(ctx, c, gameHost, o)
}

func noRedirect(*http.Request, []*http.Request) error {
	return errors.New("a redirect is not followed over http")
}

func fetchLoopback(ctx context.Context, raw string, size int) ([]byte, error) {
	if size < 0 || size > maxLoopback {
		return nil, errors.New("archive too large")
	}
	client := loopbackClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", shownURL(req.URL), res.Status)
	}
	b, err := io.ReadAll(fetch.Counted(ctx, io.LimitReader(res.Body, maxLoopback+1)))
	if err == nil && len(b) > maxLoopback {
		err = errors.New("archive too large")
	}
	return b, err
}

func fetchHTTPS(ctx context.Context, base *http.Client, u *url.URL, size int) ([]byte, error) {
	// a download that stops is given up by watched (download.go); this bounds one that only trickles
	client := http.Client{Timeout: 10 * time.Minute}
	if base != nil {
		client = *base
	}
	hosts := []string{u.Hostname()}
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || r.URL.Scheme != "https" ||
			!slices.ContainsFunc(hosts, func(h string) bool { return strings.EqualFold(h, r.URL.Hostname()) }) {
			return errors.New("refused a redirect")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", shownURL(u), res.Status)
	}
	limit := MaxOffered
	if size > 0 {
		limit = size
	}
	b, err := io.ReadAll(fetch.Counted(ctx, io.LimitReader(res.Body, int64(limit)+1)))
	if err == nil && len(b) > limit {
		err = errors.New("archive too large")
	}
	return b, err
}

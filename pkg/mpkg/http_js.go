// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package mpkg

// The downloads of offered packages through the registered browser transport (package fetch), with
// what is refused of its answers.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"

	"github.com/waypointmu/waypointmu/fetch"
)

// httpClient: a browser build has no client to supply.
type httpClient struct{}

func offerClient(gmcpkg.HTTPOptions) *httpClient { return nil }

// FetchOfferVia: a browser makes its own requests, so the client is not used.
func FetchOfferVia(ctx context.Context, _ *http.Client, gameHost string, o gmcpkg.Offer) ([]byte, bool, error) {
	return FetchOffer(ctx, nil, gameHost, o)
}

// fetchLoopback reaches the address the caller has checked names this computer (loopbackHTTP): a
// page cannot choose the address dialed. No redirect is followed.
func fetchLoopback(ctx context.Context, raw string, size int) ([]byte, error) {
	if size < 0 || size > maxLoopback {
		return nil, errors.New("archive too large")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	res, err := fetch.RoundTrip(ctx, fetch.TransportRequest{Method: "GET", URL: raw, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	if res.Redirected {
		res.Body.Close()
		return nil, errors.New("a redirect is not followed over http")
	}
	return readOffered(ctx, res, raw, maxLoopback)
}

// fetchHTTPS downloads from u. The browser follows redirects itself, so the address it ended at
// must be https on the same host, or the answer is thrown away.
func fetchHTTPS(ctx context.Context, _ *httpClient, u *url.URL, size int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	res, err := fetch.RoundTrip(ctx, fetch.TransportRequest{Method: "GET", URL: u.String()})
	if err != nil {
		return nil, err
	}
	if res.Redirected {
		to, err := url.Parse(res.URL)
		if err != nil || to.Scheme != "https" || !strings.EqualFold(to.Hostname(), u.Hostname()) {
			res.Body.Close()
			return nil, errors.New("refused a redirect")
		}
	}
	limit := MaxOffered
	if size > 0 {
		limit = size
	}
	return readOffered(ctx, res, shownURL(u), limit)
}

func readOffered(ctx context.Context, res *fetch.TransportResponse, what string, limit int) ([]byte, error) {
	defer res.Body.Close()
	if res.Status != 200 {
		return nil, fmt.Errorf("%s: %d %s", what, res.Status, res.StatusText)
	}
	b, err := io.ReadAll(fetch.Counted(ctx, io.LimitReader(res.Body, int64(limit)+1)))
	if err == nil && len(b) > limit {
		err = errors.New("archive too large")
	}
	return b, err
}

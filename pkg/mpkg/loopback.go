// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// A game being developed on this computer has no certificate. In developer mode, and only when
// both the game connected to and the package's address are on this computer, an offered package
// may be fetched over plain http; the player is told so. Everywhere else an address is https
// (gmcpkg document 07, section 1).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// HTTPNote is the line a consent question carries for a package fetched this way.
const HTTPNote = "Fetched over plain http from this computer (developer mode): nothing protected it on the way."

// maxLoopback bounds such a download.
const maxLoopback = MaxArchive

func loopbackName(host string) bool {
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loopbackHTTP reports whether an offer's address may be fetched over http: origin is the game's
// host:port as connected to.
func loopbackHTTP(origin, raw string) bool {
	host, _, err := net.SplitHostPort(origin)
	if err != nil || !loopbackName(host) {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "http" && u.User == nil && loopbackName(u.Hostname())
}

func fetchLoopback(ctx context.Context, raw string, size int) ([]byte, error) {
	if size < 0 || size > maxLoopback {
		return nil, errors.New("archive too large")
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	client := http.Client{
		Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("a redirect is not followed over http")
		},
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true,
			// whatever a name resolves to, only this computer is reached
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := dialer.DialContext(ctx, network, address)
				if err != nil {
					return nil, err
				}
				if a, ok := c.RemoteAddr().(*net.TCPAddr); !ok || !a.IP.IsLoopback() {
					c.Close()
					return nil, errors.New("not an address of this computer")
				}
				return c, nil
			}},
	}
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
		return nil, fmt.Errorf("%s: %s", req.URL.Redacted(), res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxLoopback+1))
	if err == nil && len(b) > maxLoopback {
		err = errors.New("archive too large")
	}
	return b, err
}

// fetchedHere fills in the bytes of offers that may be fetched over http, and says whether any
// was. Another offer is left as it is, for the standard to fetch or refuse.
func fetchedHere(ctx context.Context, developer bool, origin string, offers []gmcpkg.Offer) ([]gmcpkg.Offer, bool, []error) {
	var used bool
	var failed []error
	out := make([]gmcpkg.Offer, len(offers))
	copy(out, offers)
	for i, o := range out {
		if !developer || o.Data != nil || !loopbackHTTP(origin, o.URL) {
			continue
		}
		b, err := fetchLoopback(ctx, o.URL, o.Size)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", o.ID, err))
			continue
		}
		out[i].Data, used = b, true
	}
	return out, used, failed
}

// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Packages a game offers to a world held by a relay (RelayWorld; docs/design/05-forwarding.md,
// "GMCP+ through a relay"). This computer installs them, with its own questions and trust; it
// fetches the bytes itself when it can reach the address. An address it cannot reach (the relay
// computer's own, or one only the relay can get to) is fetched by the relay and passed on. The
// relay is only transport: the size, the hash and the release the game offered are checked here.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// MaxOffered bounds an offered archive fetched here or passed on by a relay.
const MaxOffered = 16 << 20

// RelayFetch gets an offered archive's bytes through the relay holding a world. plain says the
// relay fetched them over http.
type RelayFetch func(ctx context.Context, o gmcpkg.Offer) (data []byte, plain bool, err error)

// RelayNote is the line a consent question carries for a package the relay fetched over http.
const RelayNote = "Fetched over plain http on the relay's computer and passed on by the relay (developer mode)."

// RelayOriginHost is the host an offer's origin is filed under for a game a relay reaches at host.
// "127.0.0.1" on a relay is not this computer, so such a game gets a name of its own, and trust
// given to a game on this computer is never given to it.
func RelayOriginHost(host, relay string) string {
	if !loopbackName(host) {
		return host
	}
	slug := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '-'
	}, relay)
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "relay"
	}
	return slug[:min(len(slug), 60)] + ".relay.invalid"
}

// FetchOffer gets the archive of an offer of the game at gameHost: https from the game's own host,
// or http when both the game and the address are on this computer. A relay uses it to fetch for a
// display, a rendering client to fetch for itself. plain says http was used.
func FetchOffer(ctx context.Context, client *http.Client, gameHost string, o gmcpkg.Offer) (b []byte, plain bool, err error) {
	if o.Size < 0 || o.Size > MaxOffered {
		return nil, false, errors.New("archive too large")
	}
	u, err := url.Parse(o.URL)
	if err != nil || u.Host == "" || u.User != nil {
		return nil, false, errors.New("not a usable address")
	}
	gameHost = strings.Trim(gameHost, "[]")
	switch {
	case u.Scheme == "http" && loopbackName(u.Hostname()) && loopbackName(gameHost):
		b, err = fetchLoopback(ctx, o.URL, o.Size)
		plain = true
	case u.Scheme == "https" && (strings.EqualFold(u.Hostname(), gameHost) || loopbackName(u.Hostname()) && loopbackName(gameHost)):
		b, err = fetchHTTPS(ctx, client, u, o.Size)
	default:
		return nil, false, fmt.Errorf("%s is not an https address of the game's own host", u.Redacted())
	}
	if err != nil {
		return nil, plain, err
	}
	return b, plain, CheckOffered(o, b)
}

// CheckOffered checks bytes against what the offer says of them.
func CheckOffered(o gmcpkg.Offer, b []byte) error {
	switch {
	case len(b) > MaxOffered:
		return errors.New("archive too large")
	case o.Size != 0 && len(b) != o.Size:
		return errors.New("the size differs from the offer")
	case o.SHA256 != "" && !strings.EqualFold(o.SHA256, gmcpkg.Hash(b)):
		return errors.New("the bytes differ from the offer")
	}
	return nil
}

func fetchHTTPS(ctx context.Context, base *http.Client, u *url.URL, size int) ([]byte, error) {
	client := http.Client{Timeout: 2 * time.Minute}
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
		return nil, fmt.Errorf("%s: %s", u.Redacted(), res.Status)
	}
	limit := MaxOffered
	if size > 0 {
		limit = size
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err == nil && len(b) > limit {
		err = errors.New("archive too large")
	}
	return b, err
}

// fetchedForRelay fills in the bytes of a relay world's offers. An address of "this computer" in
// such an offer means the relay's, so it is never fetched here.
func fetchedForRelay(ctx context.Context, developer bool, client *http.Client, origin string, relay RelayFetch, offers []gmcpkg.Offer) ([]gmcpkg.Offer, bool, []error) {
	var used bool
	var failed []error
	host, _, _ := net.SplitHostPort(origin)
	out := slices.Clone(offers)
	for i, o := range out {
		if o.Data != nil || o.URL == "" {
			continue
		}
		u, err := url.Parse(o.URL)
		if err != nil {
			continue
		}
		here := loopbackName(u.Hostname())
		var direct error
		if !here && u.Scheme == "https" {
			b, _, err := FetchOffer(ctx, client, host, o)
			if err == nil {
				out[i].Data = b
				continue
			}
			direct = err
		}
		out[i].URL = "" // never an address of this computer's, whatever happens next
		switch {
		case u.Scheme == "http" && !developer:
			failed = append(failed, fmt.Errorf("%s: its address is plain http; that is allowed only in developer mode", o.ID))
		case relay == nil:
			failed = append(failed, fmt.Errorf("%s: its address cannot be reached from this computer", o.ID))
		default:
			b, plain, err := relay(ctx, o)
			if err == nil && plain && !developer {
				err = errors.New("fetched over plain http, which is allowed only in developer mode")
			}
			if err == nil {
				err = CheckOffered(o, b)
			}
			if err != nil {
				if direct != nil {
					err = fmt.Errorf("%v; through the relay: %w", direct, err)
				}
				failed = append(failed, fmt.Errorf("%s: %w", o.ID, err))
				continue
			}
			out[i].Data, used = b, used || plain
		}
	}
	return out, used, failed
}

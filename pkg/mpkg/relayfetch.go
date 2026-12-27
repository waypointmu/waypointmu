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
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// MaxOffered bounds an offered archive fetched here or passed on by a relay.
const MaxOffered = 16 << 20

// RelayFetch gets an offered archive's bytes through the relay holding a world. plain says the
// relay fetched them over http.
type RelayFetch func(ctx context.Context, o gmcpkg.Offer) (data []byte, plain bool, err error)

// Fallback is how a program reaches a game's web server through the relay its connection goes through
// (Options.RelayFallback).
type Fallback struct {
	Fetch RelayFetch
	// Refused, when set, says that this program cannot use the certificate of the web server o is on, so
	// that no direct download is tried. It may ask the relay.
	Refused func(ctx context.Context, o gmcpkg.Offer) bool
}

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

// hidden is an error whose text had the query of a signed link in it.
type hidden struct {
	msg string
	err error
}

func (h hidden) Error() string { return h.msg }
func (h hidden) Unwrap() error { return h.err }

// hideQuery takes the query of u out of err's text: it is what lets its holder fetch.
func hideQuery(err error, u *url.URL) error {
	if err == nil || u.RawQuery == "" || !strings.Contains(err.Error(), u.RawQuery) {
		return err
	}
	return hidden{strings.ReplaceAll(err.Error(), "?"+u.RawQuery, ""), err}
}

// shownURL is u as a message may give it: no user, query or fragment.
func shownURL(u *url.URL) string {
	c := *u
	c.User, c.RawQuery, c.ForceQuery, c.Fragment, c.RawFragment = nil, "", false, "", ""
	return c.String()
}

// FetchOffer gets the archive of an offer of the game at gameHost: https from the game's own host,
// or http when both the game and the address are on this computer. A relay uses it to fetch for a
// display, a rendering client to fetch for itself. plain says http was used.
func FetchOffer(ctx context.Context, client *httpClient, gameHost string, o gmcpkg.Offer) (b []byte, plain bool, err error) {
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
		return nil, false, fmt.Errorf("%s is not an https address of the game's own host", shownURL(u))
	}
	if err != nil {
		return nil, plain, hideQuery(err, u)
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

// fetchedOrThrough fills in the bytes of the offers on the game's own https server: directly, and through the
// relay when that does not work or cannot (f). Another offer is left for the standard to fetch or refuse; one
// that neither way gets is left without an address, so that it is not asked for a third time.
func fetchedOrThrough(ctx context.Context, client *httpClient, origin string, f Fallback, offers []gmcpkg.Offer) ([]gmcpkg.Offer, []error) {
	var failed []error
	host, _, _ := net.SplitHostPort(origin)
	out := slices.Clone(offers)
	for i, o := range out {
		u, err := url.Parse(o.URL)
		if o.Data != nil || o.URL == "" || err != nil || u.Scheme != "https" || u.User != nil || !strings.EqualFold(u.Hostname(), host) {
			continue
		}
		var direct error
		if f.Refused == nil || !f.Refused(ctx, o) {
			b, _, err := FetchOffer(ctx, client, host, o)
			if err == nil {
				out[i].Data = b
				continue
			}
			direct = err
		}
		b, _, err := f.Fetch(ctx, o)
		if err == nil {
			err = CheckOffered(o, b)
		}
		if err == nil {
			out[i].Data = b
			continue
		}
		err = hideQuery(err, u)
		if direct != nil {
			err = fmt.Errorf("%v; through the relay: %w", direct, err)
		} else {
			err = fmt.Errorf("through the relay: %w", err)
		}
		failed = append(failed, fmt.Errorf("%s: %w", o.ID, err))
		out[i].URL = ""
	}
	return out, failed
}

// fetchedForRelay fills in the bytes of a relay world's offers. An address of "this computer" in
// such an offer means the relay's, so it is never fetched here.
func fetchedForRelay(ctx context.Context, developer bool, client *httpClient, origin string, relay RelayFetch, offers []gmcpkg.Offer) ([]gmcpkg.Offer, bool, []error) {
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

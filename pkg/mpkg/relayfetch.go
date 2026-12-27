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
	"net/url"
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
		return mismatch("the size differs from the offer")
	case o.SHA256 != "" && !strings.EqualFold(o.SHA256, gmcpkg.Hash(b)):
		return mismatch("the bytes differ from the offer")
	}
	return nil
}

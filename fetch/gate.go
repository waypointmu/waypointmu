// SPDX-License-Identifier: GPL-3.0-or-later

package fetch

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

var (
	// ErrDenied is a request whose host the owner may not reach (net:<host> not granted).
	ErrDenied = errors.New("fetch: permission denied")
	// ErrUnavailable is a Gate with no client for the owner.
	ErrUnavailable = errors.New("fetch: network access is not available")
)

// Gate runs scripts' requests (Lua's wpmu.http, JS's wpmu.http, Mudlet's getHTTP family) for one
// engine: the URL is checked against the owner's client (https, http only where the world allows
// it), then perm decides net:<host> (the player's own scripts are allowed; a package asks once per
// host, and concurrent requests to one host share that one question), then the request runs on
// core's network workers. It is loop-owned: call Do on the loop.
type Gate struct {
	Loop *core.Loop
	Src  core.Source
	// Perm decides net:<host>; nil allows every host.
	Perm *perm.Manager
	// Client is the owner's client (its world's http rule, cookie jar and size cap); nil or a nil
	// result fails the request with ErrUnavailable.
	Client func(p perm.Principal) *Client

	asking map[askKey][]func(bool)
}

type askKey struct {
	kind            perm.Kind
	id, world, hash string
	cap             perm.Capability
}

// Do runs req for p. why is shown in the permission prompt. progress (nil for none) and done run
// on the loop, always after Do has returned; done runs exactly once. Errors: the URL's (ErrHTTP,
// ErrScheme, a parse error), ErrDenied, ErrUnavailable, and Do's.
func (g *Gate) Do(p perm.Principal, req Request, why string, progress func(Progress), done func(Response, error)) {
	fail := func(err error) {
		g.Loop.Post(g.Src, func() { done(Response{URL: req.URL}, err) })
	}
	var cl *Client
	if g.Client != nil {
		cl = g.Client(p)
	}
	if cl == nil {
		fail(ErrUnavailable)
		return
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		fail(err)
		return
	}
	if err := cl.checkURL(u); err != nil {
		fail(err)
		return
	}
	c := perm.Net(u.Hostname())
	g.allowed(p, c, why, func(ok bool) {
		if !ok {
			fail(fmt.Errorf("%w: %s was not granted", ErrDenied, c))
			return
		}
		var prog func(Progress)
		if progress != nil {
			prog = func(pr Progress) { g.Loop.Post(g.Src, func() { progress(pr) }) }
		}
		core.Async(g.Loop, g.Src, func(ctx context.Context) (Response, error) { return cl.Do(ctx, req, prog) }, done)
	})
}

// allowed asks perm once for concurrent requests of p needing c.
func (g *Gate) allowed(p perm.Principal, c perm.Capability, why string, answer func(bool)) {
	if g.Perm == nil {
		answer(true)
		return
	}
	switch g.Perm.Check(p, c) {
	case perm.Allow:
		answer(true)
		return
	case perm.Deny:
		answer(false)
		return
	}
	k := askKey{p.Kind, p.ID, p.World, p.Hash, c}
	if g.asking == nil {
		g.asking = map[askKey][]func(bool){}
	}
	if waiting, ok := g.asking[k]; ok {
		g.asking[k] = append(waiting, answer)
		return
	}
	g.asking[k] = []func(bool){answer}
	g.Perm.Request(p, c, why, func(ok bool) {
		waiting := g.asking[k]
		delete(g.asking, k)
		for _, a := range waiting {
			a(ok)
		}
	})
}

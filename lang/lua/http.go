// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sort"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/fetch"
)

// HTTPHost is the optional part of the Host behind wpmu.http and Mudlet's getHTTP family
// (docs/design/03-go-client-api.md, fetch). The client implements it over a fetch.Gate: the URL
// checked against the world's rule (https; http only where the world allows it), net:<host>
// decided by perm for the owner (a package asks the player once per host; the player's own
// scripts need no grant), the request on a network worker.
type HTTPHost interface {
	// HTTP runs req for owner (a script, plugin or package name; "" for the player's own) of
	// world. progress (may be nil) and done run on the loop after HTTP has returned; done runs
	// exactly once.
	HTTP(world, owner string, req fetch.Request, progress func(fetch.Progress), done func(fetch.Response, error))
}

// HTTP runs req through the host's HTTPHost. A host without one fails every request with
// fetch.ErrUnavailable; done still runs later, never inside this call. For Go extensions
// (lang/lua/mudlet's getHTTP family) as well as wpmu.http.
func (r *Runtime) HTTP(world, owner string, req fetch.Request, progress func(fetch.Progress), done func(fetch.Response, error)) {
	if h, ok := r.host.(HTTPHost); ok {
		h.HTTP(world, owner, req, progress, done)
		return
	}
	r.host.Schedule(0, func() { done(fetch.Response{URL: req.URL}, fetch.ErrUnavailable) })
}

// HTTPResponseTable is resp as a Lua table: status (absent when no response arrived), reason
// (absent when empty), url, headers and cookies (name -> value), body.
func HTTPResponseTable(L *glua.LState, resp fetch.Response, body bool) *glua.LTable {
	t := L.CreateTable(0, 6)
	if resp.Status != 0 {
		t.RawSetString("status", glua.LNumber(resp.Status))
	}
	if resp.Reason != "" {
		t.RawSetString("reason", glua.LString(resp.Reason))
	}
	h := L.CreateTable(0, len(resp.Headers))
	for _, x := range resp.Headers {
		h.RawSetString(x.Name, glua.LString(x.Value))
	}
	t.RawSetString("headers", h)
	c := L.CreateTable(0, len(resp.Cookies))
	names := make([]string, 0, len(resp.Cookies))
	for k := range resp.Cookies {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		c.RawSetString(k, glua.LString(resp.Cookies[k]))
	}
	t.RawSetString("cookies", c)
	if body {
		t.RawSetString("url", glua.LString(resp.URL))
		t.RawSetString("body", glua.LString(resp.Body))
	}
	return t
}

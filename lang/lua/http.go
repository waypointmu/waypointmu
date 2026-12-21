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

// httpTable is wpmu.http: request(url, opts, callback). opts: method ("GET"), headers (name ->
// value), body, maxSize. callback(response, err) runs later as its own call: response is the
// table HTTPResponseTable builds (any status, 404 included), err a message when no response
// arrived (refused scheme, permission denied, network error, size cap).
func (r *Runtime) httpTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 2)
	t.RawSetString("request", L.NewFunction(func(L *glua.LState) int {
		req := fetch.Request{URL: L.CheckString(1)}
		var cb *glua.LFunction
		switch v := L.Get(2).(type) {
		case *glua.LFunction:
			cb = v
		case *glua.LTable:
			httpOpts(L, v, &req)
			cb = L.OptFunction(3, nil)
		case *glua.LNilType:
			cb = L.OptFunction(3, nil)
		default:
			L.ArgError(2, "options table or callback expected")
		}
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		world, owner := r.cur.world, so.name
		r.HTTP(world, owner, req, nil, func(resp fetch.Response, err error) {
			if cb == nil {
				return
			}
			args := []glua.LValue{HTTPResponseTable(r.L, resp, true)}
			if err != nil {
				args = append(args, glua.LString(err.Error()))
			}
			_, _ = r.Call(CallHandler, owner, world, cb, args...)
		})
		L.Push(glua.LTrue)
		return 1
	}))
	// fetch(url, opts) is request's synchronous form: the script is suspended (coro.go) until the
	// response arrives and fetch returns it (response, err as request's callback gets them). Only
	// where a script can wait: not under pcall, in a nested call or a trigger condition.
	t.RawSetString("fetch", L.NewFunction(func(L *glua.LState) int {
		req := fetch.Request{URL: L.CheckString(1)}
		switch v := L.Get(2).(type) {
		case *glua.LTable:
			httpOpts(L, v, &req)
		case *glua.LNilType:
		default:
			L.ArgError(2, "options table expected")
		}
		if !r.cur.live {
			L.Push(glua.LNil)
			L.Push(glua.LString("wpmu.http.fetch: not while replaying"))
			return 2
		}
		world, owner := r.cur.world, so.name
		w, n := r.Suspend(L, SuspendSpec{Fn: "wpmu.http.fetch", Timeout: NoTimeout})
		r.HTTP(world, owner, req, nil, func(resp fetch.Response, err error) {
			vals := []glua.LValue{HTTPResponseTable(r.L, resp, true)}
			if err != nil {
				vals = append(vals, glua.LString(err.Error()))
			}
			w.Resume(vals...)
		})
		return n
	}))
	// download(url, path): wpmu.http.download, a 2xx body saved in the package's own folder (download.go)
	t.RawSetString("download", L.NewFunction(func(L *glua.LState) int { return r.httpDownload(L, so) }))
	return t
}

// httpOpts reads request options: method, headers, body, maxSize.
func httpOpts(L *glua.LState, v *glua.LTable, req *fetch.Request) {
	req.Method = luaOptString(L, v, "method")
	req.Body = []byte(luaOptString(L, v, "body"))
	if n, ok := v.RawGetString("maxSize").(glua.LNumber); ok {
		req.MaxSize = int64(n)
	}
	switch hs := v.RawGetString("headers").(type) {
	case *glua.LTable:
		req.Header = map[string]string{}
		hs.ForEach(func(k, v glua.LValue) {
			ks, ok1 := k.(glua.LString)
			vs, ok2 := v.(glua.LString)
			if !ok1 || !ok2 {
				L.ArgError(2, "headers: names and values must be strings")
			}
			req.Header[string(ks)] = string(vs)
		})
	case *glua.LNilType:
	default:
		L.ArgError(2, "headers must be a table")
	}
}

func luaOptString(L *glua.LState, t *glua.LTable, k string) string {
	switch v := t.RawGetString(k).(type) {
	case glua.LString:
		return string(v)
	case *glua.LNilType:
		return ""
	default:
		L.ArgError(2, k+" must be a string")
	}
	return ""
}

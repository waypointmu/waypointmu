package engine

import (
	"net/http/cookiejar"
	"path/filepath"

	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/perm"
)

// http.go: scripts' web requests (Lua's wpmu.http, Mudlet's getHTTP family) through one
// fetch.Gate: the world's http rule (allowHTTP), net:<host> from the scripts' perm manager (a
// package asks once per host; the player's own scripts need no grant), the request on a network
// worker. Each owner keeps a cookie jar for the session (waypointmu docs/design/14, "HTTP").

var _ lua.HTTPHost = luaHost{}

type httpState struct {
	gate *fetch.Gate
	jars map[perm.Principal]*cookiejar.Jar
}

func (e *Engine) httpGate() *fetch.Gate {
	if e.http != nil {
		return e.http.gate
	}
	st := &httpState{jars: map[perm.Principal]*cookiejar.Jar{}}
	st.gate = &fetch.Gate{Loop: e.loop, Src: srcEngine, Perm: e.scr().pm, Client: func(p perm.Principal) *fetch.Client {
		k := perm.Principal{Kind: p.Kind, ID: p.ID, World: p.World, Hash: p.Hash}
		jar := st.jars[k]
		if jar == nil {
			jar, _ = cookiejar.New(nil)
			st.jars[k] = jar
		}
		return fetch.New(fetch.Config{CacheDir: filepath.Join(e.data, "cache", "fetch"), AllowHTTP: e.allowHTTP(p),
			UserAgent: WireName + "/" + e.o.Version, Jar: jar, HTTP: e.webClient(fetch.DefaultTimeout)})
	}}
	e.http = st
	return st.gate
}

// HTTP implements lang/lua.HTTPHost: the owner is the player's own scripts or a world package
// (speechPrincipal's mapping).
func (h luaHost) HTTP(world, owner string, req fetch.Request, progress func(fetch.Progress), done func(fetch.Response, error)) {
	h.e.httpGate().Do(h.e.speechPrincipal(world, owner), req, "web requests", progress, done)
}

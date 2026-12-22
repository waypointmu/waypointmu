// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
)

// httpFakeHost implements HTTPHost over a real fetch.Gate: the player's own scripts are the user,
// anything else a world package that is denied.
type httpFakeHost struct {
	*fakeHost
	g *fetch.Gate
}

type denyAsker struct{}

func (denyAsker) Ask(_ perm.Question, a func(perm.Answer)) { a(perm.DenyAnswer) }

func (h *httpFakeHost) HTTP(world, owner string, req fetch.Request, progress func(fetch.Progress), done func(fetch.Response, error)) {
	p := perm.Principal{Kind: perm.User, World: world}
	if owner == "pkg" {
		p = perm.Principal{Kind: perm.WorldPkg, ID: owner, World: world}
	}
	h.g.Do(p, req, "test", progress, done)
}

func TestHTTPRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Fixture", "1")
		io.WriteString(w, r.Method+" "+r.Header.Get("X-Test")+" "+string(b))
	}))
	defer srv.Close()
	loop := core.NewLoop(core.LoopOptions{})
	defer loop.Close()
	base := newFakeHost()
	h := &httpFakeHost{fakeHost: base, g: &fetch.Gate{Loop: loop, Perm: perm.NewManager(perm.Options{Asker: denyAsker{}}),
		Client: func(perm.Principal) *fetch.Client { return fetch.New(fetch.Config{AllowHTTP: true}) }}}
	rt := New(h, Options{Clock: base})
	base.rt = rt
	t.Cleanup(rt.Close)
	if err := rt.LoadString("t", `
	  function show(r, err)
	    wpmu.log(tostring(r.status) .. " " .. tostring(r.body) .. " " .. tostring(r.headers["X-Fixture"]) .. " " .. tostring(err))
	  end
	  assert(wpmu.http.request("`+srv.URL+`/echo", {method = "PUT", headers = {["X-Test"] = "h"}, body = "data"}, show))
	  wpmu.http.request("`+srv.URL+`/gone", show)
	`); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for strings.Count(base.logText(), "\n") < 2 && len(base.logs) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("no answer: %s", base.logText())
		}
		loop.RunUntilIdle()
		time.Sleep(time.Millisecond)
	}
	lt := base.logText()
	for _, w := range []string{"200 PUT h data 1 nil", "404 404 page not found\n nil nil"} {
		if !strings.Contains(lt, w) {
			t.Errorf("missing %q in %q", w, lt)
		}
	}
	// a bad header is the call's error (nil and a message, as every table entry answers)
	if err := rt.Exec("w", `local r, err = wpmu.http.request("https://x/", {headers = {1}}, function() end)
	  assert(r == true or err)
	  wpmu.http.request("https://x/", {headers = {1}}, function(r, err) wpmu.log("bad " .. tostring(err)) end)`); err != nil {
		t.Fatalf("header error: %v", err)
	}
	for i := 0; i < 200 && !strings.Contains(base.logText(), "bad "); i++ {
		loop.RunUntilIdle()
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(base.logText(), "headers must be") {
		t.Fatalf("header error: %q", base.logText())
	}
}

func TestHTTPWithoutHost(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `wpmu.http.request("https://example.invalid/", function(r, err) wpmu.log("got " .. tostring(r) .. " " .. err) end)`)
	h.advance(time.Millisecond)
	if lt := h.logText(); !strings.Contains(lt, "got nil "+fetch.ErrUnavailable.Error()) {
		t.Fatalf("%q", lt)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// capture() and op_capture(): the answers to a script's commands come back to it, and are neither
// shown nor run through triggers.
func TestScriptCapture(t *testing.T) {
	port := thinkGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "cap", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("cap|game|Welcome.") })
	e.ExecTyped("", `/def -i got = /set ok=$[map_get(event_data(),'ok')]%; /set result=$[json_encode(map_get(event_data(),'result'))]`)
	e.ExecTyped("", `/def -i short = /test capture("examine me", "got")`)
	e.ExecTyped("", "/short")
	eventually(t, r, "capture()", func() bool { return e.Var("ok") == "1" })
	if got := e.Var("result"); got != `["Me(#1)","Owner: Me"]` {
		t.Errorf("capture(): %s", got)
	}
	e.ExecTyped("", "/set ok=")
	e.ExecTyped("", `/def -i long = /await r := op_capture("examine me", "{\\"reject\\": \\"^Owner\\"}")%; /set ok=$[map_get(r,'ok')]%; /set result=$[json_encode(map_get(r,'result'))]`)
	e.ExecTyped("", "/long")
	eventually(t, r, "op_capture", func() bool { return e.Var("ok") == "1" })
	if got := e.Var("result"); got != `["Me(#1)"]` {
		t.Errorf("op_capture with reject: %s\n%s", got, r.dump())
	}
	if r.has("Me(#1)") || r.has("SQUATCAP") {
		t.Errorf("captured lines were shown:\n%s", r.dump())
	}
	// an option the client does not know fails the operation, it is not ignored
	e.ExecTyped("", `/def -i bad = /await r := op_capture("examine me", "{\\"nonsense\\": 1}")%; /set why=$[map_get(r,'reason')]`)
	e.ExecTyped("", "/bad")
	eventually(t, r, "unknown option", func() bool { return e.Var("why") == "error" })
}

// op_http(): the request is made and its answer comes back; a redirect to another host does not
// go there.
func TestScriptHTTP(t *testing.T) {
	other := 0
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { other++ }))
	defer elsewhere.Close()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/away" {
			http.Redirect(w, q, strings.Replace(elsewhere.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
			return
		}
		body, _ := io.ReadAll(q.Body)
		w.Header().Set("X-Test", "yes")
		_, _ = io.WriteString(w, q.Method+" "+q.Header.Get("X-Ask")+" "+string(body))
	}))
	defer web.Close()
	g := newFakeGame(t)
	e, r := newEngine(t)
	// the real network, to the two servers here
	_ = e.Do(func() { e.o.HTTP = &http.Client{} })
	if _, err := e.Connect(WorldSpec{Name: "web", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("web|game|Welcome to the test game.") })
	e.ExecTyped("", "/set cmcp_dev_loopback_http=on")
	e.ExecTyped("", `/def -i get = /await r := op_http("`+web.URL+`/x", "{\\"method\\": \\"POST\\", \\"headers\\": {\\"X-Ask\\": \\"hi\\"}, \\"body\\": \\"there\\"}")%; /set why=$[map_get(r,'reason')] $[map_get(r,'result')]%; /set ok=$[map_get(r,'ok')]%; /set status=$[map_get(map_get(r,'result'),'status')]%; /set body=$[map_get(map_get(r,'result'),'body')]`)
	e.ExecTyped("", "/get")
	eventually(t, r, "op_http", func() bool { return e.Var("ok") != "" })
	if e.Var("status") != "200" || e.Var("body") != "POST hi there" {
		t.Errorf("ok=%q why=%q status=%q body=%q\n%s", e.Var("ok"), e.Var("why"), e.Var("status"), e.Var("body"), r.dump())
	}
	e.ExecTyped("", `/def -i away = /await r := op_http("`+web.URL+`/away")%; /set away=$[map_get(r,'reason')]`)
	e.ExecTyped("", "/away")
	eventually(t, r, "redirect", func() bool { return e.Var("away") != "" })
	if other != 0 {
		t.Errorf("the redirect was followed to another host (%q)", e.Var("away"))
	}
}

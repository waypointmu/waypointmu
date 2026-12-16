// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && !js

package js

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

func TestFetchPromiseOnNetworkWorker(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	cl := fetch.New(fetch.Config{HTTP: srv.Client()})
	g := newRig(t, func(o *Options) { o.Fetch = func(perm.Principal) *fetch.Client { return cl } })
	g.mustLoad("w", "net", `export async function start() {
  const r = await wpmu.fetch("`+srv.URL+`/data.json");
  let bad = "";
  try { await wpmu.fetch("`+srv.URL+`/x", { sha256: "00" }); } catch (e) { bad = e.name; }
  wpmu.events.raise("got", JSON.parse(r.text).ok, r.sha256.length, bad);
}`)
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("got")
	if !ok {
		t.Fatalf("fetch never settled: %v", g.logs)
	}
	if r.args[0] != true || r.args[1].(float64) != 64 || r.args[2] != "Error" {
		t.Fatalf("got %v", r.args)
	}
	_ = core.APIVersion
}

func TestHTTPRequestPromise(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Fixture", "1")
		w.Write([]byte(r.Method + " " + r.Header.Get("X-Test") + " " + string(b)))
	}))
	defer srv.Close()
	cl := fetch.New(fetch.Config{HTTP: srv.Client()})
	g := newRig(t, func(o *Options) { o.Fetch = func(perm.Principal) *fetch.Client { return cl } })
	g.mustLoad("w", "net", `export async function start() {
  const r = await wpmu.http.request("`+srv.URL+`/echo", { method: "PATCH", headers: { "X-Test": "h" }, body: "b" });
  const gone = await wpmu.http.request("`+srv.URL+`/gone");
  wpmu.events.raise("got", r.status, r.text, r.headers["X-Fixture"], r.ok, gone.status, gone.ok);
}`)
	deadline := time.Now().Add(5 * time.Second)
	for {
		g.loop.RunUntilIdle()
		if _, ok := g.bus.find("got"); ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	r, ok := g.bus.find("got")
	if !ok {
		t.Fatalf("request never settled: %v", g.logs)
	}
	want := []any{float64(200), "PATCH h b", "1", true, float64(404), false}
	for i, w := range want {
		if r.args[i] != w {
			t.Fatalf("got %v, want %v", r.args, want)
		}
	}
}

type denyNet struct{}

func (denyNet) Decide(perm.Principal, perm.Capability) (perm.Decision, bool) { return perm.Deny, true }
func (denyNet) Remember(perm.Principal, perm.Capability, string) (bool, error) {
	return true, nil
}

// wpmu.http.request (which the global fetch goes through) asks for the same net permission as
// wpmu.fetch, before the network gate, and is refused with the same text.
func TestHTTPRequestNeedsNetPermission(t *testing.T) {
	hit := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hit = true }))
	defer srv.Close()
	cl := fetch.New(fetch.Config{HTTP: srv.Client()})
	g := newRig(t, func(o *Options) {
		o.Fetch = func(perm.Principal) *fetch.Client { return cl }
		o.Perm = perm.NewManager(perm.Options{Records: denyNet{}})
	})
	g.mustLoad("w", "net", `export async function start() {
  const msg = async (f) => { try { await f(); return "allowed"; } catch (e) { return e.name + ": " + e.message; } };
  wpmu.events.raise("got", await msg(() => wpmu.fetch("`+srv.URL+`/x")), await msg(() => wpmu.http.request("`+srv.URL+`/x")), await msg(() => fetch("`+srv.URL+`/x")));
}`)
	deadline := time.Now().Add(5 * time.Second)
	for {
		g.loop.RunUntilIdle()
		if _, ok := g.bus.find("got"); ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	r, ok := g.bus.find("got")
	if !ok {
		t.Fatalf("never settled: %v", g.logs)
	}
	if hit {
		t.Fatal("the request reached the network")
	}
	f, h, gf := r.args[0].(string), r.args[1].(string), r.args[2].(string)
	if !strings.HasPrefix(f, "PermissionError:") || !strings.Contains(f, "net:") {
		t.Fatalf("fetch: %q", f)
	}
	if strings.ReplaceAll(h, "wpmu.http.request", "wpmu.fetch") != f {
		t.Errorf("http.request denial %q differs from fetch's %q", h, f)
	}
	if !strings.Contains(gf, "PermissionError") {
		t.Errorf("global fetch: %q", gf)
	}
}

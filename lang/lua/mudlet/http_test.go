// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/fetch"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

type denyNetAsker struct{ asked *int }

func (a denyNetAsker) Ask(_ perm.Question, ans func(perm.Answer)) { *a.asked++; ans(perm.DenyAnswer) }

// httpLayer is a test-mode layer whose host reaches srv through a real fetch.Gate; allowHTTP is
// the world's plain-http rule, asker answers packages' net:<host> questions.
func httpLayer(t *testing.T, allowHTTP bool, asker perm.Asker) (run func(owner, code string), eval func(string) string, hits *atomic.Int32, url string) {
	t.Helper()
	hits = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, "hello")
	}))
	t.Cleanup(srv.Close)
	loop := core.NewLoop(core.LoopOptions{})
	t.Cleanup(func() { _ = loop.Close() })
	rt, m, h := newTestLayerMode(t, true)
	h.net = newFakeNet(loop)
	h.net.gate.Perm = perm.NewManager(perm.Options{Asker: asker})
	h.net.gate.Client = func(perm.Principal) *fetch.Client { return fetch.New(fetch.Config{AllowHTTP: allowHTTP}) }
	run = func(owner, code string) {
		t.Helper()
		if err := rt.Run(m.env, owner, "test", code); err != nil {
			t.Fatal(err)
		}
	}
	eval = func(expr string) string {
		t.Helper()
		run("spec", "__r = tostring("+expr+")")
		return m.env.RawGetString("__r").String()
	}
	return run, eval, hits, srv.URL
}

func TestHTTPPackageDeniedIsAnEvent(t *testing.T) {
	asked := 0
	run, eval, hits, url := httpLayer(t, true, denyNetAsker{&asked})
	run("pkg:foo", `
		ok, at = getHTTP("`+url+`/x")
		registerAnonymousEventHandler("sysGetHttpError", function(_, msg, u, resp) got = msg .. " | " .. u end)
		registerAnonymousEventHandler("sysGetHttpDone", function() done = true end)
	`)
	if eval("ok") != "true" || eval("at") != url+"/x" {
		t.Fatalf("queued: %s %s", eval("ok"), eval("at"))
	}
	run("spec", `waitForEvent("sysGetHttpError", 1000)`)
	if g := eval("got"); !strings.Contains(g, "net:127.0.0.1 was not granted") || !strings.HasSuffix(g, " | "+url+"/x") {
		t.Fatalf("got %q", g)
	}
	if hits.Load() != 0 || asked != 1 || eval("done") != "nil" {
		t.Fatalf("hits %d asked %d done %s", hits.Load(), asked, eval("done"))
	}
	// the player's own scripts need no grant
	run("spec", `getHTTP("`+url+`/y"); ev, u, body = waitForEvent("sysGetHttpDone", 2000)`)
	if eval("body") != "hello" || asked != 1 {
		t.Fatalf("own script: %s (asked %d)", eval("body"), asked)
	}
}

func TestHTTPPlainHTTPRefusedIsAnEvent(t *testing.T) {
	asked := 0
	run, eval, hits, url := httpLayer(t, false, denyNetAsker{&asked})
	run("spec", `ok = postHTTP("data", "`+url+`/x"); ev, msg, u = waitForEvent("sysPostHttpError", 1000)`)
	if eval("ok") != "true" || !strings.Contains(eval("msg"), "plain http is not allowed") || hits.Load() != 0 {
		t.Fatalf("%s %q hits %d", eval("ok"), eval("msg"), hits.Load())
	}
}

func TestDownloadFileStaysInTheSandbox(t *testing.T) {
	asked := 0
	run, eval, hits, url := httpLayer(t, true, denyNetAsker{&asked})
	// a package writes only in its own folder; nothing is downloaded for a path it may not use
	run("pkg:foo", `ok = downloadFile(getMudletHomeDir() .. "/elsewhere.txt", "`+url+`/f")`)
	run("spec", `ev, msg, file, why = waitForEvent("sysDownloadError", 1000)`)
	if eval("ok") != "true" || eval("msg") != "Couldn't save to the destination file" || !strings.Contains(eval("why"), "may use only its own folder") || hits.Load() != 0 {
		t.Fatalf("%s %q %q hits %d", eval("ok"), eval("msg"), eval("why"), hits.Load())
	}
	// outside the Mudlet home altogether
	run("spec", `ok = downloadFile("/etc/passwd-copy", "`+url+`/f"); ev, msg, file, why = waitForEvent("sysDownloadError", 1000)`)
	if !strings.Contains(eval("why"), "outside the Mudlet home") || hits.Load() != 0 {
		t.Fatalf("%q hits %d", eval("why"), hits.Load())
	}
	// a local copy reads through the sandbox too
	run("spec", `ok = downloadFile(getMudletHomeDir() .. "/copy.txt", "file:///etc/hosts"); ev, msg = waitForEvent("sysDownloadError", 1000)`)
	if !strings.Contains(eval("msg"), "outside the Mudlet home") {
		t.Fatalf("%q", eval("msg"))
	}
	// and the player's own download lands in /profile
	run("spec", `ok = downloadFile(getMudletHomeDir() .. "/f.txt", "`+url+`/f"); ev, file, n = waitForEvent("sysDownloadDone", 2000)
		local fh = io.open(getMudletHomeDir() .. "/f.txt"); body = fh:read("*a"); fh:close()`)
	if eval("n") != "5" || eval("body") != "hello" {
		t.Fatalf("%s %q", eval("n"), eval("body"))
	}
}

func TestHTTPWithoutNetwork(t *testing.T) {
	rt, m, _ := newTestLayerMode(t, true)
	if err := rt.Run(m.env, "spec", "t", `ok = getHTTP("https://example.invalid/"); ev, msg = waitForEvent("sysGetHttpError", 100)`); err != nil {
		t.Fatal(err)
	}
	if m.env.RawGetString("ok").String() != "true" || m.env.RawGetString("msg").String() != strings.TrimPrefix(fetch.ErrUnavailable.Error(), "fetch: ") {
		t.Fatalf("%v %v", m.env.RawGetString("ok"), m.env.RawGetString("msg"))
	}
}

//go:build !wpmu_nojs && !js

package js

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
)

func netRig(t *testing.T, h http.HandlerFunc, body string) []any {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	defer srv.Close()
	cl := fetch.New(fetch.Config{HTTP: srv.Client()})
	g := &rig{t: t, clk: core.NewFakeClock(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)), bus: &testBus{LocalBus: abi.NewLocalBus()}}
	g.loop = core.NewLoop(core.LoopOptions{Clock: g.clk}) // real worker pools: a request is really in flight
	rs, err := New(Options{Loop: g.loop, Events: g.bus, Fetch: func(perm.Principal) *fetch.Client { return cl },
		Log: func(level, pkg, text string) { g.logs = append(g.logs, level+" "+pkg+": "+text) }})
	if err != nil {
		t.Fatal(err)
	}
	g.rs = rs
	t.Cleanup(func() { rs.Close(); g.loop.Close() })
	g.mustLoad("w", "net", strings.ReplaceAll(body, "@URL@", srv.URL))
	deadline := time.Now().Add(5 * time.Second)
	for {
		g.loop.RunUntilIdle()
		g.clk.Advance(50 * time.Millisecond)
		if _, ok := g.bus.find("probe"); ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	e, ok := g.bus.find("probe")
	if !ok {
		t.Fatalf("no probe: %v", g.logs)
	}
	return e.args
}

func TestStdMultipartBodyBytes(t *testing.T) {
	var bodies []string
	var cts []string
	netRig(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		cts = append(cts, r.Header.Get("Content-Type"))
		w.Write([]byte("ok"))
	}, `export async function start() {
  const fd = new FormData(); fd.append("note", "hi\nthere"); fd.append("na\"me", new Blob([new Uint8Array([0, 255, 128, 10])], { type: "image/png" }), "p.png");
  await wpmu.http.request("@URL@/a", { method: "POST", body: fd });
  await wpmu.http.request("@URL@/b", { method: "POST", body: new URLSearchParams({ a: "1 2" }) });
  await wpmu.http.request("@URL@/c", { method: "POST", body: new Blob(["xyz"], { type: "text/x" }), headers: { "content-type": "mine" } });
  await wpmu.http.request("@URL@/d", { method: "POST", body: new Uint8Array([1, 2, 3, 255]) });
  wpmu.events.raise("probe", 1);
}`)
	if len(bodies) != 4 {
		t.Fatalf("%d requests", len(bodies))
	}
	b := strings.Split(strings.Split(cts[0], "boundary=")[1], ";")[0]
	want := "--" + b + "\r\nContent-Disposition: form-data; name=\"note\"\r\n\r\nhi\r\nthere\r\n--" + b +
		"\r\nContent-Disposition: form-data; name=\"na%22me\"; filename=\"p.png\"\r\nContent-Type: image/png\r\n\r\n\x00\xff\x80\n\r\n--" + b + "--\r\n"
	if bodies[0] != want {
		t.Fatalf("multipart:\n%q\nwant\n%q", bodies[0], want)
	}
	if bodies[1] != "a=1+2" || cts[1] != "application/x-www-form-urlencoded;charset=UTF-8" {
		t.Errorf("urlencoded %q %q", bodies[1], cts[1])
	}
	if bodies[2] != "xyz" || cts[2] != "mine" {
		t.Errorf("blob %q %q", bodies[2], cts[2])
	}
	if bodies[3] != "\x01\x02\x03\xff" {
		t.Errorf("bytes %q", bodies[3])
	}
}

func TestStdFetchAbortSignal(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	got := netRig(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fast" {
			w.Write([]byte("fast"))
			return
		}
		select {
		case <-release:
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	}, `export async function start() {
  const out = [];
  const pre = new AbortController(); pre.abort();
  for (const fn of [
    () => wpmu.fetch("@URL@/slow", { signal: pre.signal }),
    () => wpmu.http.request("@URL@/slow", { signal: AbortSignal.timeout(30) }),
    () => wpmu.fetch("@URL@/slow", { signal: (() => { const c = new AbortController(); setTimeout(() => c.abort(new Error("mine")), 20); return c.signal; })() }),
  ]) { try { await fn(); out.push("resolved"); } catch (e) { out.push(e.name + ":" + e.message.slice(0, 12)); } }
  const ok = await wpmu.fetch("@URL@/fast", { signal: new AbortController().signal });
  let bad; try { await wpmu.fetch("@URL@/fast", { signal: {} }); } catch (e) { bad = e.name; }
  wpmu.events.raise("probe", out.join("|"), ok.text, bad);
}`)
	want := "AbortError:signal is ab|TimeoutError:The operatio|Error:mine"
	if fmt.Sprint(got[0]) != want || got[1] != "fast" || got[2] != "TypeError" {
		t.Fatalf("%v", got)
	}
}

// Realistic browser-library snippets, run unchanged (smoke tests).
func TestStdLibrarySnippets(t *testing.T) {
	probeEq(t, `
// 1. event emitter on EventTarget
class Bus extends EventTarget { on(n, f) { const h = (e) => f(...e.detail); this.addEventListener(n, h); return () => this.removeEventListener(n, h); } emit(n, ...a) { this.dispatchEvent(new CustomEvent(n, { detail: a })); } }
const bus = new Bus(), seen = []; const off = bus.on("m", (a, b) => seen.push(a + b)); bus.emit("m", 1, 2); off(); bus.emit("m", 3, 4);
// 2. uuid via getRandomValues
const uuid = () => ([1e7] + -1e3 + -4e3 + -8e3 + -1e11).split("").map((c) => c === "-" ? c : (c ^ crypto.getRandomValues(new Uint8Array(1))[0] & 15 >> c / 4).toString(16)).join("");
const u = uuid();
// 3. global detection
const root = typeof self !== "undefined" ? self : typeof window !== "undefined" ? window : globalThis;
const isBrowser = typeof window !== "undefined" && typeof document !== "undefined";
// 4. fetch wrapper with timeout
const withTimeout = (ms) => { const ac = new AbortController(); const id = setTimeout(() => ac.abort(), ms); return { signal: ac.signal, done: () => clearTimeout(id) }; };
const wt = withTimeout(10);
const aborted = new Promise((res) => wt.signal.addEventListener("abort", () => res(wt.signal.reason.name)));
// 5. multipart building
const fd = new FormData(); fd.append("file", new Blob(["a,b"], { type: "text/csv" }), "d.csv"); const f = fd.get("file");
aborted.then((n) => wpmu.events.raise("probe", seen.join(), u.length, root === globalThis, isBrowser, n, f.name, f.type, f.size));`,
		"3", 36, true, false, "AbortError", "d.csv", "text/csv", 3)
}

func TestStdFetchAlias(t *testing.T) {
	got := netRig(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"m":"` + r.Method + `","b":"` + string(b) + `"}`))
	}, `export async function start() {
  const r = await fetch("@URL@/x", { method: "POST", body: "hi", headers: { "X-A": "1" } });
  const j = await r.json(); let again; try { await r.text(); } catch (e) { again = e.name; }
  const r2 = await fetch("@URL@/y"); const b = await r2.blob(); const ab = await (await fetch("@URL@/y")).arrayBuffer();
  wpmu.events.raise("probe", r.ok, r.status, r.headers.get("CONTENT-TYPE"), j.m, j.b, again, b.type, b.size > 0, ab.byteLength > 0, typeof Response, typeof Headers);
}`)
	want := "[true 200 application/json POST hi TypeError application/json true true undefined undefined]"
	if fmt.Sprint(got) != want {
		t.Fatalf("%v", got)
	}
}

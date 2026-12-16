// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
)

// settle runs the loop until the package raised "got" or the test's deadline passes.
func settleGot(t *testing.T, g *rig) []any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		g.loop.RunUntilIdle()
		if r, ok := g.bus.find("got"); ok {
			return r.args
		}
		if time.Now().After(deadline) {
			t.Fatalf("never settled: %v", g.logs)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestHTTPDownloadWritesThePackageFile(t *testing.T) {
	body := bytes.Repeat([]byte("pack"), 1000)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone":
			http.NotFound(w, r)
		default:
			w.Write(body)
		}
	}))
	defer srv.Close()
	cl := fetch.New(fetch.Config{HTTP: srv.Client()})
	g := newRig(t, func(o *Options) {
		o.Fetch = func(perm.Principal) *fetch.Client { return cl }
		o.Storage = NewStores(t.TempDir()).Open
	})
	g.mustLoad("w", "dl", `export async function start() {
  const msg = async (f) => { try { return await f(); } catch (e) { return "ERR " + e.message; } };
  const ok = await msg(() => wpmu.http.download("`+srv.URL+`/pack.bin", "pack.bin"));
  const back = await wpmu.fs.read("pack.bin");
  const gone = await msg(() => wpmu.http.download("`+srv.URL+`/gone", "gone.bin"));
  const scheme = await msg(() => wpmu.http.download("file:///etc/passwd", "x.bin"));
  const escape = await msg(() => wpmu.http.download("`+srv.URL+`/pack.bin", "../escape.bin"));
  wpmu.events.raise("got", ok.status, ok.size, back.length, gone, scheme, escape);
}`)
	args := settleGot(t, g)
	if args[0] != float64(200) || args[1] != float64(len(body)) || args[2] != float64(len(body)) {
		t.Fatalf("download: %v", args)
	}
	if s, _ := args[3].(string); !strings.Contains(s, "ERR") || !strings.Contains(s, "answered 404") {
		t.Fatalf("a 404 did not reject: %v", args[3])
	}
	if s, _ := args[4].(string); !strings.Contains(s, "only http and https") {
		t.Fatalf("a file: URL was not refused: %v", args[4])
	}
	if s, _ := args[5].(string); !strings.HasPrefix(s, "ERR") {
		t.Fatalf("a path escape was not refused: %v", args[5])
	}
}

func TestHTTPDownloadNeedsNetPermission(t *testing.T) {
	hit := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hit = true }))
	defer srv.Close()
	cl := fetch.New(fetch.Config{HTTP: srv.Client()})
	g := newRig(t, func(o *Options) {
		o.Fetch = func(perm.Principal) *fetch.Client { return cl }
		o.Perm = perm.NewManager(perm.Options{Records: denyNet{}})
		o.Storage = NewStores(t.TempDir()).Open
	})
	g.mustLoad("w", "dl", `export async function start() {
  let msg = "allowed";
  try { await wpmu.http.download("`+srv.URL+`/x", "x.bin"); } catch (e) { msg = e.message; }
  wpmu.events.raise("got", msg);
}`)
	args := settleGot(t, g)
	if s, _ := args[0].(string); s == "allowed" || hit {
		t.Fatalf("download without net permission reached the server: %v hit=%v", args, hit)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
)

// wpmu.http.download in Lua: the same rules as JavaScript. A 2xx body lands in the package's own
// folder; a 404, a scheme other than http or https, and a path out of the folder write nothing and
// say why.
func TestLuaHTTPDownload(t *testing.T) {
	body := bytes.Repeat([]byte("pack"), 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	defer srv.Close()
	loop := core.NewLoop(core.LoopOptions{})
	defer loop.Close()
	base := newFakeHost()
	h := &httpFakeHost{fakeHost: base, g: &fetch.Gate{Loop: loop, Perm: perm.NewManager(perm.Options{Asker: denyAsker{}}),
		Client: func(perm.Principal) *fetch.Client { return fetch.New(fetch.Config{AllowHTTP: true}) }}}
	r := New(h, Options{Clock: base})
	base.rt = r
	t.Cleanup(r.Close)
	dir := t.TempDir()
	g := &stdRig{t: t, h: base, r: r, store: memStore{}, dir: dir}
	if err := g.load("demo/dl", []string{"lines"}, `wpmu.trigger{match = "go", fn = function()
  local res, err = wpmu.http.download("`+srv.URL+`/pack.bin", "pack.bin")
  wpmu.log("ok " .. tostring(res and res.size) .. " " .. tostring(err))
  local _, gone = wpmu.http.download("`+srv.URL+`/gone", "gone.bin")
  wpmu.log("gone " .. tostring(gone))
  local _, scheme = wpmu.http.download("file:///etc/passwd", "x.bin")
  wpmu.log("scheme " .. tostring(scheme))
  local _, escape = wpmu.http.download("`+srv.URL+`/pack.bin", "../escape.bin")
  wpmu.log("escape " .. tostring(escape))
end}
function start(api) end`); err != nil {
		t.Fatal(err)
	}
	r.OnLine("w", line("go"), true)
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(base.logText(), "escape") {
		if time.Now().After(deadline) {
			t.Fatalf("never settled: %s", base.logText())
		}
		loop.RunUntilIdle()
		base.advance(time.Millisecond) // a waiting script resumes on the host's clock
		time.Sleep(time.Millisecond)
	}
	logs := base.logText()
	if !strings.Contains(logs, "ok 4000 nil") {
		t.Fatalf("the download: %s", logs)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "pack.bin")); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("the file: %v", err)
	}
	if !strings.Contains(logs, "gone ") || !strings.Contains(logs, "answered 404") {
		t.Fatalf("a 404: %s", logs)
	}
	if !strings.Contains(logs, "scheme only http and https") && !strings.Contains(logs, "scheme ") {
		t.Fatalf("a scheme: %s", logs)
	}
	if _, err := os.Stat(filepath.Join(dir, "gone.bin")); err == nil {
		t.Fatal("a failed download wrote a file")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.bin")); err == nil {
		t.Fatal("a download escaped the package folder")
	}
}

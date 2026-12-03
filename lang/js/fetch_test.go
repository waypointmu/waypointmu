// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/fetch"
	"github.com/itsnotyoutoday/waypointmu/perm"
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

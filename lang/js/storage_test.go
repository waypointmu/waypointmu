// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/store"
)

// localStorage: browser semantics over the package's store, synchronous from the realm's copy, kept
// across a restart of the package, private from wpmu.store's keys, and bounded by the quota.
func TestLocalStorage(t *testing.T) {
	kv, err := store.OpenKV(filepath.Join(t.TempDir(), "kv"))
	if err != nil {
		t.Skipf("no key/value store in this build: %v", err)
	}
	t.Cleanup(func() { kv.Close() })
	g := newRig(t, func(o *Options) {
		o.Storage = func(perm.Principal) (Storage, error) { return Storage{KV: kv}, nil }
		o.LocalStorageQuota = func(string) int { return 64 }
	})
	r := g.mustLoad("w", "ls", `export async function start() {
  localStorage.setItem("b", "2");
  localStorage.setItem("a", 1);
  const first = [localStorage.length, localStorage.key(0), localStorage.getItem("a"), localStorage.getItem("zz")];
  localStorage.removeItem("b");
  let quota = "";
  try { localStorage.setItem("big", "x".repeat(100)); } catch (e) { quota = e.name; }
  await wpmu.store.set("plain", {n: 1});
  const keys = await wpmu.store.keys("");
  wpmu.events.raise("ls", first, localStorage.length, quota, keys);
}`)
	g.loop.RunUntilIdle()
	e, ok := g.bus.find("ls")
	if !ok {
		t.Fatalf("no result; logs %v", g.logs)
	}
	first := e.args[0].([]any)
	if first[0] != float64(2) || first[1] != "a" || first[2] != "1" || first[3] != nil {
		t.Fatalf("first %v", first)
	}
	if e.args[1] != float64(1) || e.args[2] != "QuotaExceededError" {
		t.Fatalf("after remove and over quota: %v", e.args)
	}
	if ks := e.args[3].([]any); len(ks) != 1 || ks[0] != "plain" {
		t.Fatalf("wpmu.store.keys shows localStorage's keys: %v", ks)
	}
	r.Close()
	// a new start of the package sees what it kept
	g.mustLoad("w", "ls", `export function start() { wpmu.events.raise("again", localStorage.getItem("a"), localStorage.length); }`)
	g.loop.RunUntilIdle()
	if e, ok := g.bus.find("again"); !ok || e.args[0] != "1" || e.args[1] != float64(1) {
		t.Fatalf("after restart %v %v (logs %s)", e, ok, strings.Join(g.logs, "; "))
	}
}

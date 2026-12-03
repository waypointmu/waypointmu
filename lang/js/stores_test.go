// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
)

// Stores: localStorage and wpmu.store work through the folder store, each package in each world
// has its own, what a package keeps survives a restart of the runtime, and the default quota is
// 5 MiB.
func TestStoresPerPackagePerWorld(t *testing.T) {
	root := t.TempDir()
	run := func(mod func(*Options)) (*rig, *Stores) {
		st := NewStores(root)
		g := newRig(t, func(o *Options) {
			o.Storage = st.Open
			if mod != nil {
				mod(o)
			}
		})
		t.Cleanup(func() { st.Close() })
		return g, st
	}
	g, st := run(nil)
	set := `export async function start(ctx) {
  localStorage.setItem("who", ctx.pkg.id + "@" + ctx.world);
  await wpmu.store.set("n", {who: ctx.pkg.id});
  wpmu.events.raise("set", ctx.pkg.id, ctx.world);
}`
	g.mustLoad("w1", "a", set)
	g.mustLoad("w1", "b", set)
	g.mustLoad("w2", "a", set)
	g.loop.RunUntilIdle()
	if strings.Contains(strings.Join(g.logs, "\n"), "not available") {
		t.Fatalf("storage not wired: %v", g.logs)
	}
	if _, err := os.Stat(filepath.Join(st.Dir(perm.Principal{Kind: perm.WorldPkg, ID: "a", World: "w1"}))); err != nil {
		t.Fatal(err)
	}
	g.rs.Close()
	st.Close()

	// a new runtime over the same folder: each package sees only its own, in its own world
	g2, _ := run(nil)
	get := `export async function start(ctx) {
  const v = await wpmu.store.get("n");
  wpmu.events.raise("got", ctx.pkg.id, ctx.world, localStorage.getItem("who"), localStorage.length, v && v.who);
}`
	for _, w := range []struct{ world, id string }{{"w1", "a"}, {"w1", "b"}, {"w2", "a"}, {"w2", "b"}} {
		g2.mustLoad(w.world, w.id, get)
	}
	g2.loop.RunUntilIdle()
	n := 0
	for _, e := range g2.bus.got {
		if e.name != "got" {
			continue
		}
		n++
		id, world := e.args[0].(string), e.args[1].(string)
		if world == "w2" && id == "b" { // never stored anything
			if e.args[2] != nil || e.args[3] != float64(0) || e.args[4] != nil {
				t.Fatalf("w2/b sees another's storage: %v", e.args)
			}
			continue
		}
		if e.args[2] != id+"@"+world || e.args[3] != float64(1) || e.args[4] != id {
			t.Fatalf("%s@%s after restart: %v (logs %v)", id, world, e.args, g2.logs)
		}
	}
	if n != 4 {
		t.Fatalf("%d results; logs %v", n, g2.logs)
	}
}

func TestStoresDefaultQuota(t *testing.T) {
	st := NewStores(t.TempDir())
	t.Cleanup(func() { st.Close() })
	g := newRig(t, func(o *Options) { o.Storage = st.Open })
	g.mustLoad("w", "q", `export function start() {
  const mib = "x".repeat(1024 * 1024);
  let ok = 0, err = "";
  try { for (let i = 0; i < 6; i++) { localStorage.setItem("k" + i, mib); ok++; } } catch (e) { err = e.name; }
  wpmu.events.raise("quota", ok, err);
}`)
	g.loop.RunUntilIdle()
	e, ok := g.bus.find("quota")
	if !ok || e.args[0] != float64(4) || e.args[1] != "QuotaExceededError" {
		t.Fatalf("5 MiB quota: %v %v (logs %v)", e, ok, g.logs)
	}
}

func TestStoresEscapeNames(t *testing.T) {
	st := NewStores("/root")
	for _, p := range []perm.Principal{{ID: "..", World: ".."}, {ID: "a/../../b", World: "x"}, {ID: "", World: ""}} {
		d := st.Dir(p)
		if !strings.HasPrefix(d, "/root/") || strings.Count(d, "/") != 3 || strings.Contains(d, "..") {
			t.Fatalf("%+v -> %s", p, d)
		}
	}
	if st.Dir(perm.Principal{ID: "a.b"}) == st.Dir(perm.Principal{ID: "a_b"}) {
		t.Fatal("names collide")
	}
	st.Close()
	if _, err := st.Open(perm.Principal{ID: "a"}); err == nil {
		t.Fatal("open after close")
	}
}

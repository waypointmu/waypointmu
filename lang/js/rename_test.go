// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A world renamed while its packages run keeps their realms, and their storage follows the new
// name: what was kept before the rename is read after it.
func TestRenameWorldKeepsRealmsAndStorage(t *testing.T) {
	st := NewStores(t.TempDir())
	t.Cleanup(func() { st.Close() })
	g := newRig(t, func(o *Options) { o.Storage = st.Open })
	r := g.mustLoad("w", "ls", `export async function start() { await wpmu.store.set("k", "before"); wpmu.events.raise("set"); }
globalThis.check = async function () { wpmu.events.raise("got", await wpmu.store.get("k")); };`)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("set"); !ok {
		t.Fatalf("no store; logs %s", strings.Join(g.logs, "; "))
	}
	if !g.rs.RenameWorld("w", "v") {
		t.Fatal("rename refused")
	}
	if err := st.RenameWorld("w", "v"); err != nil {
		t.Fatal(err)
	}
	if rt, ok := g.rs.Lookup("v"); !ok || rt.realms["ls"] != r {
		t.Fatal("the realm did not move")
	}
	if _, ok := g.rs.Lookup("w"); ok {
		t.Fatal("old name kept a runtime")
	}
	if _, err := os.Stat(filepath.Join(st.Root, escapeName("v"))); err != nil {
		t.Fatalf("storage folder did not move: %v", err)
	}
	if r.owner.World != "" && r.owner.World != "v" {
		t.Fatalf("realm owner world %q", r.owner.World)
	}
	if err := r.Eval(`check()`); err != nil {
		t.Fatal(err)
	}
	g.loop.RunUntilIdle()
	if e, ok := g.bus.find("got"); !ok || e.args[0] != "before" {
		t.Fatalf("after rename %v %v (logs %s)", e, ok, strings.Join(g.logs, "; "))
	}
}

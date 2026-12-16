//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/vfs"
)

// wpmu.fs.watch: fn(path) when the package's own file changes, looked at once a second; unwatch
// stops it; a name outside the package's files is refused.
func TestFSWatchPollsOwnFiles(t *testing.T) {
	mem := vfs.NewMem(vfs.Options{})
	if err := mem.WriteFile("w.txt", []byte("one")); err != nil {
		t.Fatal(err)
	}
	g := newRig(t, func(o *Options) {
		o.Storage = func(perm.Principal) (Storage, error) { return Storage{FS: mem}, nil }
	})
	r := g.mustLoad("w", "watch", `let n = 0;
globalThis.h = wpmu.fs.watch("w.txt", (p) => { n++; wpmu.events.raise("changed" + n, p); });
for (const bad of ["../x", "/etc/passwd"]) {
  try { wpmu.fs.watch(bad, () => {}); wpmu.events.raise("bad", bad); } catch (e) { wpmu.events.raise("refused", bad); }
}
export function start() {}`)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("bad"); ok {
		t.Fatal("a name outside the files was watched")
	}
	if _, ok := g.bus.find("refused"); !ok {
		t.Fatal("no refusal for a name outside the files")
	}
	g.clk.Advance(time.Second)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("changed1"); ok {
		t.Fatal("a change before any write")
	}
	if err := mem.WriteFile("w.txt", []byte("three")); err != nil {
		t.Fatal(err)
	}
	g.clk.Advance(time.Second)
	g.loop.RunUntilIdle()
	if got, ok := g.bus.find("changed1"); !ok || len(got.args) == 0 || got.args[0] != "w.txt" {
		t.Fatalf("the change did not reach the callback: %+v %v", got, ok)
	}
	if err := r.Eval(`wpmu.fs.unwatch(globalThis.h)`); err != nil {
		t.Fatal(err)
	}
	if err := mem.WriteFile("w.txt", []byte("five!")); err != nil {
		t.Fatal(err)
	}
	g.clk.Advance(2 * time.Second)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("changed2"); ok {
		t.Fatal("a file changed after unwatch still called back")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// A world's realms run in the world's context, the one its Lua state uses; it closes with the
// world's runtime.
func TestRuntimeContext(t *testing.T) {
	g := newRig(t, nil)
	cs, err := core.NewContexts(g.loop, core.ContextsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	g.rs.SetContexts(cs)
	lua := cs.Open(core.KindWorld, "nexus") // the world's Lua state holds it too
	r := g.mustLoad("nexus", "a", `export function start() {}
globalThis.where = () => 1;`)
	rt := g.rs.World("nexus")
	if rt.Context() != lua {
		t.Fatalf("context %v, want the world's", rt.Context())
	}
	before := lua.State().Runs
	if err := r.Eval(`where()`); err != nil {
		t.Fatal(err)
	}
	if lua.State().Runs != before+1 {
		t.Fatalf("runs %d -> %d", before, lua.State().Runs)
	}
	if g.rs.World("").Context().ID() != "user" {
		t.Fatal("world \"\" is the user's context")
	}
	rt.Close()
	if _, ok := cs.World("nexus"); !ok {
		t.Fatal("closed while the Lua state still holds it")
	}
	cs.Release(lua)
	if _, ok := cs.World("nexus"); ok {
		t.Fatal("not closed")
	}
}

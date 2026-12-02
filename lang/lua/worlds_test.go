// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// Each world gets its own Lua state: a global set by a script in one world is invisible in another.
func TestWorldsAreIsolated(t *testing.T) {
	hosts := map[string]*fakeHost{}
	ws := NewWorlds(func(world string) Host {
		h := newFakeHost()
		hosts[world] = h
		return h
	}, Options{})
	t.Cleanup(ws.CloseAll)
	a, b := ws.Get("alpha"), ws.Get("beta")
	if a == b || ws.Get("alpha") != a {
		t.Fatal("Get must return one runtime per world")
	}
	if err := a.Exec("alpha", `shared = "alpha's"`); err != nil {
		t.Fatal(err)
	}
	if err := b.Exec("beta", `assert(shared == nil, "leaked: " .. tostring(shared))`); err != nil {
		t.Fatal(err)
	}
	if got := ws.Names(); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Fatalf("names = %v", got)
	}
	ws.Close("alpha")
	if _, ok := ws.Lookup("alpha"); ok {
		t.Fatal("closed world still listed")
	}
}

// A world's override applies to its runtime only, inherits the global settings, and reaches a
// runtime that already exists.
func TestWorldLimitsOverride(t *testing.T) {
	ws := NewWorlds(func(string) Host { return newFakeHost() }, Options{})
	t.Cleanup(ws.CloseAll)
	ws.SetLimits(core.ScriptLimits{Memory: 96 << 20})
	ws.SetWorldLimits("nexus", core.ScriptLimits{Deadline: core.Duration(3 * time.Second), LuaMaxInstructions: 1_000_000})
	n, o := ws.Get("nexus"), ws.Get("other")
	if n.opts.MaxInstructions != 1_000_000 || n.opts.Limits.Handler.Hard != 3*time.Second || n.opts.MaxHeapGrowth != 96<<20 {
		t.Fatalf("nexus: %d %v %d", n.opts.MaxInstructions, n.opts.Limits.Handler.Hard, n.opts.MaxHeapGrowth)
	}
	if o.opts.MaxInstructions != 50_000_000 || o.opts.Limits.Handler.Hard != time.Second || o.opts.MaxHeapGrowth != 96<<20 {
		t.Fatalf("other: %d %v %d", o.opts.MaxInstructions, o.opts.Limits.Handler.Hard, o.opts.MaxHeapGrowth)
	}
	ws.SetWorldLimits("other", core.ScriptLimits{LuaMaxInstructions: 200_000})
	if o.opts.MaxInstructions != 200_000 {
		t.Fatal("override must reach an existing runtime")
	}
	// the override really bounds a script: a loop past 200,000 instructions is stopped
	if err := o.Exec("other", `local i = 0 while true do i = i + 1 end`); err == nil {
		t.Fatal("instruction budget from the override not applied")
	}
	ws.SetWorldLimits("nexus", core.ScriptLimits{})
	if n.opts.MaxInstructions != 50_000_000 || n.opts.Limits.Handler.Hard != time.Second {
		t.Fatal("removing the override must restore the global settings")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "testing"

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

// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// A world whose Lua dialect was never chosen (no lua_mode anywhere), with a native Lua state
// already running: installing a Mudlet package turns Mudlet mode on for it, the package runs and
// its label is drawn. Before, the package was installed "enabled, not running" and nothing showed.
// After a restart of the world's Lua the dialect still follows the package; a world set to native
// keeps native.
func TestMudletPackageTurnsMudletModeOn(t *testing.T) {
	g := newFakeGame(t)
	e, r := newMudletEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "mud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("mud|game|Welcome to the test game.") })
	e.Exec("mud", "/lua x = 1") // a native Lua state runs
	eventually(t, r, "native lua", func() bool {
		on := false
		_ = e.Do(func() { _, on = e.sc.lua.Lookup("mud") })
		return on
	})
	if e.isMudletSync("mud") {
		t.Fatal("Mudlet mode before any package")
	}
	xml := filepath.Join(t.TempDir(), "uitest.xml")
	if err := os.WriteFile(xml, []byte(testPkgXML), 0o644); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go answerConsents(e, stop, make(chan PkgConsent, 4))
	defer close(stop)
	msg, err := e.PackageInstall("mud", xml, "")
	if err != nil {
		t.Fatalf("install: %v (%s)\n%s", err, msg, r.dump())
	}
	if !e.isMudletSync("mud") {
		t.Fatalf("mud does not run Mudlet mode after a Mudlet package: %s\n%s", msg, r.dump())
	}
	eventually(t, r, "the package's label", func() bool {
		tr, ok := mudletTree(e, "mud", "mudlet")
		return ok && findNode(tr.Root, "w:pkglabel") != nil
	})
	list := e.PackageList("mud")
	if len(list) != 1 || !list[0].Enabled || len(list[0].Running) == 0 {
		t.Fatalf("list %+v", list)
	}
	var mode string
	_ = e.Do(func() { mode = e.worldLuaMode("mud") })
	if mode != "mudlet" {
		t.Fatalf("mode %q", mode)
	}
	// %lua_mode=native is the player's choice: it wins over the packages
	e.Exec("", "/set lua_mode=native")
	_ = e.Do(func() { mode = e.worldLuaMode("mud") })
	if mode != "native" {
		t.Fatalf("mode %q after /set lua_mode=native", mode)
	}
	// an attached world never gets a Lua state here
	_ = e.Do(func() {
		if e.pkgManager().Owned("@sq1/live", "x") != nil {
			t.Error("a runtime for an attached world")
		}
		if _, on := e.sc.lua.Lookup("@sq1/live"); on {
			t.Error("a Lua state for an attached world")
		}
	})
}

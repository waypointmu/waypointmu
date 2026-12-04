// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// pkgConfined is mpkg.Confined (a package in a world context is confined to it), restated here so
// lang/lua's tests do not import the package manager.
func pkgConfined(world, owner string) bool { return world != "" && strings.HasPrefix(owner, "pkg:") }

// The rows of docs/design/25 7.1 the port enforces, for native Lua: a world package (confined)
// cannot send, echo or run TF toward another world, cannot run TF at all, finds no API for the
// world list or connecting other worlds; the user's own scripts are unchanged.
func TestPortConfinesWorldPackages(t *testing.T) {
	cs := newContexts(t)
	h := newFakeHost()
	w := NewWorlds(func(string) Host { return h }, Options{Clock: h})
	w.SetContexts(cs, pkgConfined)
	t.Cleanup(w.CloseAll)
	r := w.Get("A")
	if err := r.LoadString("pkg:gui", `
		local r = {}
		r[#r+1] = tostring(select(2, wpmu.send("x", "B")))
		r[#r+1] = tostring(select(2, wpmu.echo("x", "B")))
		r[#r+1] = tostring(select(2, wpmu.tf("/send -w B x")))
		r[#r+1] = tostring(select(2, wpmu.tf("/echo own", "A")))
		r[#r+1] = type(wpmu.worlds) .. type(wpmu.connect) .. type(wpmu.world_list)
		wpmu.send(table.concat(r, "|"), "A")
	`); err != nil {
		t.Fatal(err)
	}
	if len(h.sends) != 1 || h.sends[0].world != "A" {
		t.Fatalf("sends %v", h.sends)
	}
	got := strings.Split(h.sends[0].text, "|")
	if !strings.Contains(got[0], "reaches only its own world") || !strings.Contains(got[1], "reaches only its own world") ||
		!strings.Contains(got[2], "only for your own scripts") || !strings.Contains(got[3], "only for your own scripts") ||
		got[4] != "nilnilnil" {
		t.Fatalf("results %q", got)
	}
	if len(h.tf) != 0 || len(h.echoes) != 0 {
		t.Fatalf("tf %v echoes %v", h.tf, h.echoes)
	}
	// a handler the package registered is confined when it runs too
	if err := r.LoadString("pkg:gui", `wpmu.on("connect", function() wpmu.send("from a handler", "B") end)`); err != nil {
		t.Fatal(err)
	}
	r.FireEventFor("A", "connect", nil, true)
	// the user's own script in the same world: unchanged
	if err := r.LoadString("aliases", `wpmu.send("mine", "B") wpmu.tf("/echo hi", "B")`); err != nil {
		t.Fatal(err)
	}
	if len(h.sends) != 2 || h.sends[1] != (sent{"B", "mine"}) || len(h.tf) != 1 {
		t.Fatalf("user: sends %v tf %v", h.sends, h.tf)
	}
}

// Exclusions are enforced at the port (25 1.1, 7.4): a client-wide package in the user's global
// context may not name a world excluded from its activation, and that world's events are not
// delivered to it; other worlds and the user's own handlers are unaffected.
func TestPortExclusions(t *testing.T) {
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = l.Close() })
	cs, err := core.NewContexts(l, core.ContextsOptions{Excluded: func(owner, world string) bool {
		return owner == "pkg:theme" && strings.EqualFold(world, "Dune")
	}})
	if err != nil {
		t.Fatal(err)
	}
	h := newFakeHost()
	w := NewWorlds(func(string) Host { return h }, Options{Clock: h})
	w.SetContexts(cs, pkgConfined)
	t.Cleanup(w.CloseAll)
	g := w.Get("")
	if err := g.LoadString("pkg:theme", `
		local ok, err = wpmu.send("x", "Dune")
		wpmu.send(tostring(ok) .. " " .. tostring(err), "Achaea")
		wpmu.on("connect", function() wpmu.send("connected", wpmu.world()) end)
	`); err != nil {
		t.Fatal(err)
	}
	if len(h.sends) != 1 || !strings.HasPrefix(h.sends[0].text, "nil ") || !strings.Contains(h.sends[0].text, "excluded") {
		t.Fatalf("sends %v", h.sends)
	}
	if err := g.LoadString("mine", `wpmu.on("connect", function() wpmu.send("mine", wpmu.world()) end)`); err != nil {
		t.Fatal(err)
	}
	h.sends = nil
	g.FireEventFor("Dune", "connect", nil, true)
	g.FireEventFor("Achaea", "connect", nil, true)
	want := []sent{{"World-Dune", "mine"}, {"World-Achaea", "connected"}, {"World-Achaea", "mine"}} // wpmu.world() is the display name
	if len(h.sends) != len(want) {
		t.Fatalf("sends %v, want %v", h.sends, want)
	}
	for i := range want {
		if h.sends[i] != want[i] {
			t.Fatalf("sends %v, want %v", h.sends, want)
		}
	}
	// a world package excluded from its own world (an every-world activation's exclusion) runs
	// nothing there
	r := w.Get("Dune")
	h.sends = nil
	err = r.LoadString("pkg:theme", `wpmu.on("connect", function() wpmu.send("x") end)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Call(CallHandler, "pkg:theme", "Dune", r.L.NewFunction(nil))
	if !errors.Is(err, core.ErrExcludedWorld) {
		t.Fatalf("call into an excluded world: %v", err)
	}
	r.FireEventFor("Dune", "connect", nil, true)
	if len(h.sends) != 0 {
		t.Fatalf("delivered: %v", h.sends)
	}
}

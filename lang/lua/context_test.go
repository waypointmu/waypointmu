// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
)

func newContexts(t *testing.T) *core.Contexts {
	t.Helper()
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = l.Close() })
	cs, err := core.NewContexts(l, core.ContextsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

// A world's runtime runs in the world's context; the user's global runtime in "user". The context
// closes with the runtime.
func TestWorldsContexts(t *testing.T) {
	cs := newContexts(t)
	h := newFakeHost()
	w := NewWorlds(func(string) Host { return h }, Options{Clock: h})
	w.SetContexts(cs, nil)
	r := w.Get("A")
	g := w.Get("")
	if r.Context() == nil || r.Context().ID() != "world:A" || g.Context().ID() != "user" {
		t.Fatalf("contexts %v %v", r.Context(), g.Context())
	}
	if err := r.LoadString("s", `wpmu.send("x", "A")`); err != nil {
		t.Fatal(err)
	}
	if st := r.Context().State(); st.Runs != 1 {
		t.Fatalf("runs %+v", st)
	}
	w.Close("A")
	if _, ok := cs.World("A"); ok {
		t.Fatal("world context outlived its runtime")
	}
	w.CloseAll()
	if len(cs.List()) != 0 {
		t.Fatalf("left open: %v", cs.List())
	}
}

// The port's world check (24 2.4, 25 3.5): a confined owner in a world context may not name
// another world; its own world, by id or display name, is fine; an owner that is not confined
// (the user's own scripts) is unchanged.
func TestContextPortWorldCheck(t *testing.T) {
	cs := newContexts(t)
	h := newFakeHost()
	w := NewWorlds(func(string) Host { return h }, Options{Clock: h})
	w.SetContexts(cs, func(world, owner string) bool { return owner == "pkg" })
	r := w.Get("A")
	t.Cleanup(w.CloseAll)
	if err := r.LoadString("pkg", `
		ok1, err1 = wpmu.send("own", "a")
		ok2, err2 = wpmu.send("own by name", "World-A")
		ok3, err3 = wpmu.send("other", "B")
		ok4, err4 = wpmu.tf("/echo hi", "B")
		ok5, err5 = wpmu.echo("x", "B")
		result = tostring(ok1) .. tostring(ok2) .. tostring(ok3) .. tostring(ok4) .. tostring(ok5) .. " " .. tostring(err3)
		wpmu.send(result, "A")
	`); err != nil {
		t.Fatal(err)
	}
	if err := r.LoadString("user", `uok = wpmu.send("from the user", "B")`); err != nil {
		t.Fatal(err)
	}
	got := h.sends[2].text
	h.sends = append(h.sends[:2], h.sends[3:]...)
	if !strings.HasPrefix(got, "truetruenilnilnil ") || !strings.Contains(got, "reaches only its own world") {
		t.Fatalf("result %q", got)
	}
	want := []sent{{"a", "own"}, {"World-A", "own by name"}, {"B", "from the user"}}
	if len(h.sends) != len(want) {
		t.Fatalf("sends %v", h.sends)
	}
	for i := range want {
		if h.sends[i] != want[i] {
			t.Fatalf("sends %v", h.sends)
		}
	}
	if len(h.tf) != 0 || len(h.echoes) != 0 {
		t.Fatalf("tf %v echoes %v", h.tf, h.echoes)
	}
	if err := r.ctx.Port().CheckWorld("B"); !errors.Is(err, core.ErrOtherWorld) {
		t.Fatal(err)
	}
}

// Without contexts nothing changes: a world runtime may name any world.
func TestNoContextsUnchanged(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `wpmu.send("x", "B")`)
	if r.Context() != nil || len(h.sends) != 1 || h.sends[0].world != "B" {
		t.Fatalf("%v %v", r.Context(), h.sends)
	}
}

// BenchmarkEventContext measures one Lua event handler call with and without a world context.
func BenchmarkEventContext(b *testing.B) {
	for _, withCtx := range []bool{false, true} {
		name := "none"
		if withCtx {
			name = "context"
		}
		b.Run(name, func(b *testing.B) {
			h := newFakeHost()
			w := NewWorlds(func(string) Host { return h }, Options{Clock: h})
			if withCtx {
				l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
				defer l.Close()
				cs, _ := core.NewContexts(l, core.ContextsOptions{})
				w.SetContexts(cs, nil)
			}
			defer w.CloseAll()
			r := w.Get("A")
			if err := r.LoadString("s", `n = 0 wpmu.on("connect", function() n = n + 1 end)`); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				r.FireEventFor("A", "connect", nil, true)
			}
		})
	}
}

// A world renamed while its Lua runs keeps its state; its context follows the new name (the port's
// world check with it), and a confined package may name the new name and not the old one.
func TestWorldsRename(t *testing.T) {
	cs := newContexts(t)
	h := newFakeHost()
	var hosts []string
	w := NewWorlds(func(n string) Host { hosts = append(hosts, n); return h }, Options{Clock: h})
	w.SetContexts(cs, func(world, owner string) bool { return owner == "pkg" })
	r := w.Get("A")
	if err := r.LoadString("s", `kept = 42`); err != nil {
		t.Fatal(err)
	}
	w.Get("B")
	if w.Rename("A", "B") {
		t.Fatal("renamed onto another world's runtime")
	}
	if !w.Rename("A", "C") || !cs.RenameWorld("A", "C") {
		t.Fatal("rename refused")
	}
	if got, ok := w.Lookup("C"); !ok || got != r {
		t.Fatal("runtime did not move")
	}
	if _, ok := w.Lookup("A"); ok {
		t.Fatal("old name kept the runtime")
	}
	if r.Context().ID() != "world:C" || r.Context().World() != "C" {
		t.Fatalf("context %s", r.Context().ID())
	}
	if hosts[len(hosts)-1] != "C" {
		t.Fatalf("host for %v", hosts)
	}
	if err := r.LoadString("t", `wpmu.send("x", "C")`); err != nil {
		t.Fatal(err)
	}
	if err := r.ctx.Port().CheckWorld("C"); err != nil {
		t.Fatalf("own world after rename: %v", err)
	}
	if err := r.ctx.Port().CheckWorld("A"); err == nil {
		t.Fatal("the old name still counts as the world")
	}
	w.CloseAll()
	if len(cs.List()) != 0 {
		t.Fatalf("left open: %v", cs.List())
	}
}

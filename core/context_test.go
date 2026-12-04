// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func newTestContexts(t *testing.T) (*Contexts, *Loop, *FakeClock) {
	t.Helper()
	clk := NewFakeClock(time.Unix(1000, 0))
	l := NewLoop(LoopOptions{Clock: clk, Workers: InlineWorkers})
	t.Cleanup(func() { _ = l.Close() })
	cs, err := NewContexts(l, ContextsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return cs, l, clk
}

func TestContextIDsAndRanks(t *testing.T) {
	for _, tc := range []struct {
		kind ContextKind
		name string
		id   string
		rank Rank
	}{
		{KindTF, "", "tf", RankTF},
		{KindUser, "", "user", RankExtension},
		{KindExtension, "cairn", "ext:cairn", RankExtension},
		{KindWorld, "Achaea", "world:Achaea", RankWorld},
	} {
		if got := ContextID(tc.kind, tc.name); got != tc.id {
			t.Errorf("ContextID(%s,%s) = %q, want %q", tc.kind, tc.name, got, tc.id)
		}
		if k, n := ParseContextID(tc.id); k != tc.kind || n != tc.name {
			t.Errorf("ParseContextID(%q) = %s %q", tc.id, k, n)
		}
		if tc.kind.Rank() != tc.rank {
			t.Errorf("%s rank %d, want %d", tc.kind, tc.kind.Rank(), tc.rank)
		}
	}
}

func TestContextsThreadsNotBuilt(t *testing.T) {
	l := NewLoop(LoopOptions{Workers: InlineWorkers})
	defer l.Close()
	if _, err := NewContexts(l, ContextsOptions{Mode: ContextsThreads}); !errors.Is(err, ErrThreadsNotBuilt) {
		t.Fatalf("threads: %v", err)
	}
}

func TestContextsOpenRelease(t *testing.T) {
	cs, _, _ := newTestContexts(t)
	var events []string
	cancel := cs.Watch(func(st ContextState, open bool) { events = append(events, fmt.Sprintf("%s %v", st.ID, open)) })
	defer cancel()
	a := cs.Open(KindWorld, "Achaea")
	b := cs.Open(KindWorld, "Achaea") // Lua and JS of one world share it
	if a != b {
		t.Fatal("one world, two contexts")
	}
	tf := cs.Open(KindTF, "ignored")
	if tf.ID() != "tf" || tf.Name() != "" || tf.World() != "" {
		t.Fatalf("tf context %q %q", tf.ID(), tf.Name())
	}
	if a.World() != "Achaea" || a.Rank() != RankWorld || !a.Inline() {
		t.Fatalf("world context %+v", a.State())
	}
	if a.Source() == tf.Source() || a.Source() < ContextSourceBase {
		t.Fatalf("sources %d %d", a.Source(), tf.Source())
	}
	if got := len(cs.List()); got != 2 {
		t.Fatalf("List: %d", got)
	}
	cs.Release(a)
	if _, ok := cs.World("Achaea"); !ok {
		t.Fatal("closed with an Open outstanding")
	}
	cs.Release(b)
	if _, ok := cs.World("Achaea"); ok || !a.Closed() {
		t.Fatal("not closed after the last Release")
	}
	ran := false
	a.Post(func() { ran = true })
	cs.Main().RunUntilIdle()
	if ran {
		t.Fatal("a closed context ran a post")
	}
	want := []string{"world:Achaea true", "tf true", "world:Achaea false"}
	if fmt.Sprint(events) != fmt.Sprint(want) {
		t.Fatalf("watch: %v", events)
	}
}

func TestContextAccounting(t *testing.T) {
	cs, l, clk := newTestContexts(t)
	w := cs.Open(KindWorld, "A")
	w.Run(func() {
		if l.CurrentContext() != w || cs.Current() != w {
			t.Error("not current inside Run")
		}
		clk.Advance(3 * time.Millisecond)
		w.Run(func() { clk.Advance(time.Millisecond) }) // nested: one entry
		if !w.State().Running {
			t.Error("not running inside Run")
		}
	})
	if l.CurrentContext() != nil {
		t.Fatal("still current after Run")
	}
	st := w.State()
	if st.Runs != 1 || st.Busy != 4*time.Millisecond || st.MaxRun != 4*time.Millisecond || st.Running {
		t.Fatalf("state %+v", st)
	}
	w.Post(func() {})
	clk.Advance(2 * time.Millisecond)
	l.RunUntilIdle()
	if st := w.State(); st.Posts != 1 || st.QueueAge != 2*time.Millisecond || st.Runs != 2 {
		t.Fatalf("after post %+v", st)
	}
}

func TestPostOrderPerContext(t *testing.T) {
	cs, l, _ := newTestContexts(t)
	a, b := cs.Open(KindWorld, "A"), cs.Open(KindWorld, "B")
	var got []string
	for i := range 3 {
		a.Post(func() { got = append(got, fmt.Sprint("a", i)) })
		b.Post(func() { got = append(got, fmt.Sprint("b", i)) })
	}
	l.RunUntilIdle()
	if fmt.Sprint(got) != "[a0 b0 a1 b1 a2 b2]" {
		t.Fatalf("order %v", got)
	}
}

func TestQueryRanks(t *testing.T) {
	cs, _, _ := newTestContexts(t)
	tf, ext, w := cs.Open(KindTF, ""), cs.Open(KindExtension, "x"), cs.Open(KindWorld, "A")
	// main never waits
	h, _ := cs.Handle(w.ID())
	if err := h.Query(context.Background(), func() {}); !errors.Is(err, ErrContextWait) {
		t.Fatalf("main query: %v", err)
	}
	if err := h.Post(func() {}); err != nil {
		t.Fatalf("main post: %v", err)
	}
	// down the ranks only
	for _, tc := range []struct {
		from, to *Context
		ok       bool
	}{
		{tf, ext, true}, {tf, w, true}, {ext, w, true},
		{w, tf, false}, {w, ext, false}, {ext, tf, false}, {ext, ext, false}, {w, w, false},
	} {
		h, err := tc.from.Handle(tc.to)
		if tc.ok != (err == nil) {
			t.Errorf("%s -> %s: %v", tc.from.ID(), tc.to.ID(), err)
			continue
		}
		if err != nil {
			if !errors.Is(err, ErrContextWait) {
				t.Errorf("%s -> %s: %v", tc.from.ID(), tc.to.ID(), err)
			}
			continue
		}
		var inside *Context
		tc.from.Run(func() {
			if err := h.Query(context.Background(), func() { inside = cs.Current() }); err != nil {
				t.Errorf("query: %v", err)
			}
		})
		if inside != tc.to {
			t.Errorf("%s -> %s ran in %v", tc.from.ID(), tc.to.ID(), inside)
		}
	}
	// an expired deadline: not run
	h2, _ := tf.Handle(w)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h2.Call(ctx, func() { t.Error("ran") }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	cs.Release(w)
	if err := h2.Query(context.Background(), func() {}); !errors.Is(err, ErrContextClosed) {
		t.Fatalf("closed: %v", err)
	}
}

func TestMainPortWorldCheck(t *testing.T) {
	cs, _, _ := newTestContexts(t)
	w := cs.Open(KindWorld, "Achaea")
	ext := cs.Open(KindExtension, "x")
	cs.Open(KindWorld, "Other")
	p := w.Port()
	for _, ok := range []string{"", "Achaea", "achaea"} {
		if err := p.CheckWorld(ok); err != nil {
			t.Errorf("own world %q: %v", ok, err)
		}
	}
	if err := p.CheckWorld("Other"); !errors.Is(err, ErrOtherWorld) {
		t.Errorf("other world: %v", err)
	}
	if err := ext.Port().CheckWorld("Other"); err != nil {
		t.Errorf("extension: %v", err)
	}
	sent := 0
	if err := p.Send("Other", func() { sent++ }); !errors.Is(err, ErrOtherWorld) || sent != 0 {
		t.Errorf("send to other: %v %d", err, sent)
	}
	if err := p.Send("", func() { sent++ }); err != nil || sent != 1 {
		t.Errorf("send own (inline: at once): %v %d", err, sent)
	}
	if err := p.PostTo("world:Other", func() {}); !errors.Is(err, ErrOtherWorld) {
		t.Errorf("post to other world: %v", err)
	}
	ranIn := ""
	if err := p.PostTo("ext:x", func() { ranIn = cs.Current().ID() }); err != nil || ranIn != "ext:x" {
		t.Errorf("post to extension: %v %q", err, ranIn)
	}
	if _, err := p.Handle("ext:x"); !errors.Is(err, ErrContextWait) {
		t.Errorf("world waiting on extension: %v", err)
	}
	if _, err := ext.Port().Handle("world:Achaea"); err != nil {
		t.Errorf("extension handle on world: %v", err)
	}
	if err := p.Do(context.Background(), func() {}); !errors.Is(err, ErrContextWait) {
		t.Errorf("port Do: %v", err)
	}
	var got any
	p.Request(func() (any, error) { return 42, nil }, func(v any, err error) { got = v })
	if got != 42 {
		t.Errorf("request (inline answers at once): %v", got)
	}
}

func TestMirrors(t *testing.T) {
	var w WorldMirrors
	if w.Load("A") != nil {
		t.Fatal("empty")
	}
	m := w.Mirror("A")
	m.Publish(&WorldState{World: "A", Prompt: "> "})
	if w.Load("A").Prompt != "> " || m.Version() != 1 || w.Mirror("A") != m {
		t.Fatal("published")
	}
	w.Forget("A")
	if w.Load("A") != nil {
		t.Fatal("forgotten")
	}
}

// BenchmarkContextRun measures what the boundary adds to each call into an inline context.
func BenchmarkContextRun(b *testing.B) {
	l := NewLoop(LoopOptions{Workers: InlineWorkers})
	defer l.Close()
	cs, _ := NewContexts(l, ContextsOptions{})
	c := cs.Open(KindWorld, "A")
	n := 0
	f := func() { n++ }
	b.ReportAllocs()
	for b.Loop() {
		c.Run(f)
	}
}

// Exclusions are enforced at the port for every context and owner (docs/design/25 7.4): the hook
// decides; without one nothing is excluded.
func TestMainPortExcluded(t *testing.T) {
	l := NewLoop(LoopOptions{Workers: InlineWorkers})
	t.Cleanup(func() { _ = l.Close() })
	cs, err := NewContexts(l, ContextsOptions{Excluded: func(owner, world string) bool {
		return owner == "pkg:theme" && world == "Dune"
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*Context{cs.Open(KindUser, ""), cs.Open(KindExtension, "theme"), cs.Open(KindWorld, "Achaea")} {
		p := c.Port()
		if err := p.CheckExcluded("pkg:theme", "Dune"); !errors.Is(err, ErrExcludedWorld) {
			t.Errorf("%s: %v", c.ID(), err)
		}
		for _, ok := range [][2]string{{"pkg:theme", "Achaea"}, {"pkg:other", "Dune"}, {"", "Dune"}, {"pkg:theme", ""}} {
			if err := p.CheckExcluded(ok[0], ok[1]); err != nil {
				t.Errorf("%s %v: %v", c.ID(), ok, err)
			}
		}
	}
	plain, _, _ := newTestContexts(t)
	if err := plain.Open(KindUser, "").Port().CheckExcluded("pkg:theme", "Dune"); err != nil {
		t.Errorf("no hook: %v", err)
	}
}

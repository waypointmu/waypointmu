// SPDX-License-Identifier: GPL-3.0-or-later

package head

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// fakeHead records what it is given; gate (when set) holds Deliver until closed.
type fakeHead struct {
	id     ID
	remote bool
	gate   chan struct{}
	fail   bool

	mu     sync.Mutex
	got    []Message
	closed string
	calls  int
}

func (f *fakeHead) ID() ID { return f.id }
func (f *fakeHead) Kind() Kind {
	if f.remote {
		return Remote
	}
	return TUI
}
func (f *fakeHead) Deliver(b []Message) error {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if f.gate != nil {
		<-f.gate
	}
	if f.fail {
		return errors.New("gone")
	}
	f.mu.Lock()
	f.got = append(f.got, b...)
	f.mu.Unlock()
	return nil
}
func (f *fakeHead) Close(reason string) { f.mu.Lock(); f.closed = reason; f.mu.Unlock() }

func (f *fakeHead) messages() []Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Message(nil), f.got...)
}

func (f *fakeHead) closedWith() string { f.mu.Lock(); defer f.mu.Unlock(); return f.closed }

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func newLoop(t *testing.T) (*core.Loop, func(func())) {
	l := core.NewLoop(core.LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	t.Cleanup(func() { l.Close(); cancel(); <-done })
	return l, func(f func()) {
		if err := l.Do(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAttachSnapshotPostAndDetach(t *testing.T) {
	l, on := newLoop(t)
	var detached []string
	var h *Hub
	on(func() {
		h = NewHub(l, 1, Options{
			Snapshot: func(i Info) []Message {
				return []Message{{Class: State, Session: "w", Key: "snap", Payload: "hello " + string(i.ID)}}
			},
			OnDetach: func(i Info, why string) { detached = append(detached, string(i.ID)+":"+why) },
		})
	})
	a := &fakeHead{id: "tui"}
	on(func() {
		if err := h.Attach(a, Info{}); err != nil {
			t.Fatal(err)
		}
		if err := h.Attach(a, Info{}); !errors.Is(err, ErrAttached) {
			t.Fatalf("second attach: %v", err)
		}
		h.Post(Message{Class: Entry, Session: "w", Seq: 1, Payload: "line 1"})
	})
	eventually(t, "snapshot then entry", func() bool { return len(a.messages()) == 2 })
	if m := a.messages(); m[0].Payload != "hello tui" || m[1].Payload != "line 1" {
		t.Fatalf("got %+v", m)
	}
	on(func() { h.Detach("tui", "bye") })
	if a.closedWith() != "bye" {
		t.Fatalf("closed %q", a.closedWith())
	}
	on(func() {
		if len(h.List()) != 0 || fmt.Sprint(detached) != "[tui:bye]" {
			t.Fatalf("list %v detached %v", h.List(), detached)
		}
		h.Post(Message{Class: Entry, Payload: "after"}) // no heads: nothing happens
	})
}

func TestSlowHeadResyncsAndNeverBlocksOthers(t *testing.T) {
	l, on := newLoop(t)
	var h *Hub
	on(func() {
		h = NewHub(l, 1, Options{QueueCap: 5, Snapshot: func(i Info) []Message {
			return []Message{{Class: Reply, Payload: "resync"}}
		}})
	})
	slow := &fakeHead{id: "slow", remote: true, gate: make(chan struct{})}
	fast := &fakeHead{id: "fast"}
	on(func() {
		h.Attach(slow, Info{})
		h.Attach(fast, Info{})
	})
	eventually(t, "slow head holding its first delivery", func() bool { slow.mu.Lock(); defer slow.mu.Unlock(); return slow.calls == 1 })
	start := time.Now()
	for g := range 10 { // 50 entries in groups the fast head keeps up with; the slow head overflows
		on(func() {
			for i := 1; i <= 5; i++ {
				h.Post(Message{Class: Entry, Session: "w", Seq: uint64(g*5 + i), Payload: g*5 + i})
			}
		})
		want := (g+1)*5 + 1 // + the snapshot
		eventually(t, "fast head kept up", func() bool { return len(fast.messages()) >= want })
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("posting waited for the slow head")
	}
	close(slow.gate)
	eventually(t, "slow head resynced", func() bool {
		for _, m := range slow.messages() {
			if m.Payload == "resync" {
				return true
			}
		}
		return false
	})
	n := 0
	for _, m := range slow.messages() {
		if m.Class == Entry {
			n++
		}
	}
	if n >= 50 {
		t.Fatalf("slow head got all %d entries: no resync happened", n)
	}
}

func TestClassRules(t *testing.T) {
	l, on := newLoop(t)
	var h *Hub
	on(func() { h = NewHub(l, 1, Options{QueueCap: 3}) })
	hd := &fakeHead{id: "h", gate: make(chan struct{})}
	on(func() { h.Attach(hd, Info{}) })
	on(func() { h.Post(Message{Class: Ephemeral, Payload: "warmup"}) })
	eventually(t, "head busy", func() bool { hd.mu.Lock(); defer hd.mu.Unlock(); return hd.calls == 1 })
	on(func() {
		h.Post(Message{Class: State, Session: "w", Key: "hp", Payload: 1})
		h.Post(Message{Class: State, Session: "w", Key: "hp", Payload: 2}) // coalesces
		h.Post(Message{Class: Model, Session: "w", Rev: 1, Payload: "m1"})
		h.Post(Message{Class: Model, Session: "w", Rev: 2, Payload: "m2"}) // coalesces
		h.Post(Message{Class: Ephemeral, Payload: "e1"})                   // queue is now at its cap (3)
		h.Post(Message{Class: Ephemeral, Payload: "e2"})                   // replaces e1 (oldest first)
		h.Post(Message{Class: Cue, Payload: "late", At: l.Clock().Now().Add(-5 * time.Second)})
		h.Post(Message{Class: Reply, Payload: "r"}) // bypasses the cap
	})
	close(hd.gate)
	eventually(t, "delivery", func() bool { return len(hd.messages()) >= 5 })
	var got []any
	for _, m := range hd.messages()[1:] {
		got = append(got, m.Payload)
	}
	if fmt.Sprint(got) != "[2 m2 e2 r]" {
		t.Fatalf("got %v, want [2 m2 e2 r]", got)
	}
}

func TestBlockedHeadIsClosedAndGoneHeadDropped(t *testing.T) {
	clk := core.NewFakeClock(time.Unix(1000, 0))
	l := core.NewLoop(core.LoopOptions{Clock: clk})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { l.Close(); cancel(); <-done }()
	on := func(f func()) { l.Do(context.Background(), f) }
	var h *Hub
	var reasons []string
	var mu sync.Mutex
	on(func() {
		h = NewHub(l, 1, Options{OnDetach: func(i Info, why string) { mu.Lock(); reasons = append(reasons, string(i.ID)+":"+why); mu.Unlock() }})
	})
	stuck := &fakeHead{id: "stuck", gate: make(chan struct{})}
	gone := &fakeHead{id: "gone", fail: true}
	on(func() {
		h.Attach(stuck, Info{})
		h.Attach(gone, Info{})
		h.Post(Message{Class: Entry, Payload: "x"})
	})
	eventually(t, "gone head dropped", func() bool { mu.Lock(); defer mu.Unlock(); return len(reasons) == 1 })
	var sa *attached
	on(func() { sa = h.heads["stuck"] })
	eventually(t, "stuck head busy", func() bool { _, busy := sa.busySince(); return busy })
	// Keep advancing until the once-a-second check closes it. Run computes its next timer from the
	// clock and then creates it; a burst of Advance calls from this goroutine can land between those
	// two steps and leave the timer past the final time, so a fixed number of Advance calls races.
	eventually(t, "stuck head closed", func() bool {
		clk.Advance(time.Second)
		return stuck.closedWith() != ""
	})
	close(stuck.gate)
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(reasons) != "[gone:gone stuck:blocked for 10s]" {
		t.Fatalf("reasons %v", reasons)
	}
}

type testHooks struct {
	skipEntry bool
	slow      bool
	attached  []string
	inputs    int
}

func (k *testHooks) Attached(h Info)                        { k.attached = append(k.attached, string(h.ID)) }
func (k *testHooks) Detached(h Info, why string)            {}
func (k *testHooks) DisplayChanged(h Info)                  {}
func (k *testHooks) FilterModel(h Info, m *Message) Verdict { return Keep }
func (k *testHooks) FilterEntry(h Info, m *Message) Verdict {
	if k.slow {
		time.Sleep(20 * time.Millisecond)
	}
	if k.skipEntry && h.Remote {
		return Skip
	}
	if m.Payload == "secret" {
		m.Payload = "[hidden]"
		return Replace
	}
	return Keep
}
func (k *testHooks) Input(h Info, in *Input) Verdict {
	k.inputs++
	if in.Text == "blocked" {
		return Skip
	}
	return Keep
}

func TestHooksFilterInputAndBudget(t *testing.T) {
	l, on := newLoop(t)
	var h *Hub
	var inputs []string
	on(func() {
		h = NewHub(l, 1, Options{OnInput: func(i Info, in Input) { inputs = append(inputs, in.Text) }})
	})
	k := &testHooks{skipEntry: true}
	local := &fakeHead{id: "local"}
	remote := &fakeHead{id: "remote", remote: true}
	on(func() {
		h.AddHooks("lua", k)
		h.Attach(local, Info{})
		h.Attach(remote, Info{Remote: true})
		h.Post(Message{Class: Entry, Payload: "secret"})
	})
	eventually(t, "local got the replaced line", func() bool { m := local.messages(); return len(m) == 1 && m[0].Payload == "[hidden]" })
	time.Sleep(20 * time.Millisecond)
	if len(remote.messages()) != 0 {
		t.Fatalf("remote got %v though the hook skipped it", remote.messages())
	}
	h.Input(Input{Head: "local", Text: "look"})
	h.Input(Input{Head: "local", Text: "blocked"})
	h.Input(Input{Head: "nobody", Text: "ignored"})
	on(func() {})
	on(func() {
		if fmt.Sprint(inputs) != "[look]" {
			t.Fatalf("inputs %v", inputs)
		}
		if fmt.Sprint(k.attached) != "[local remote]" {
			t.Fatalf("attached hooks %v", k.attached)
		}
		k.slow = true // over the 2 ms budget: switched off for that head, forwarding goes on
		h.Post(Message{Class: Entry, Payload: "a"})
		if !h.HookOff("lua", "local") {
			t.Fatal("slow hook not switched off")
		}
		h.Post(Message{Class: Entry, Payload: "b"})
	})
	eventually(t, "local still forwarded", func() bool { return len(local.messages()) == 3 })
}

func TestPrimary(t *testing.T) {
	l, on := newLoop(t)
	on(func() {
		h := NewHub(l, 1, Options{})
		h.Attach(&fakeHead{id: "r1", remote: true}, Info{Remote: true, View: "w"})
		if id, _ := h.Primary("w"); id != "r1" {
			t.Fatalf("primary %q", id)
		}
		h.Attach(&fakeHead{id: "tui"}, Info{View: "w"})
		if id, _ := h.Primary("w"); id != "tui" {
			t.Fatalf("local head viewing w should win, got %q", id)
		}
		if id, ok := h.Primary("other"); !ok || id != "tui" {
			t.Fatalf("no head views other: the first local head, got %q %v", id, ok)
		}
		h.Close()
	})
}

// Resync throws away what is queued for one head and queues its snapshot again.
func TestResyncRequeuesSnapshot(t *testing.T) {
	l, on := newLoop(t)
	var h *Hub
	n := 0
	on(func() {
		h = NewHub(l, 1, Options{Snapshot: func(i Info) []Message {
			n++
			return []Message{{Class: Reply, Payload: fmt.Sprintf("snap %d", n)}}
		}})
	})
	a := &fakeHead{id: "r", remote: true, gate: make(chan struct{})}
	on(func() { h.Attach(a, Info{Remote: true}) })
	eventually(t, "first delivery held", func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.calls == 1 })
	on(func() {
		h.Post(Message{Class: Entry, Seq: 1, Payload: "stale"})
		h.Resync("r")
		h.Resync("nobody")
		if in, ok := h.Info("r"); !ok || !in.Remote {
			t.Fatalf("Info = %+v %v", in, ok)
		}
	})
	close(a.gate)
	eventually(t, "snapshot after resync", func() bool { return len(a.messages()) == 2 })
	if m := a.messages(); m[0].Payload != "snap 1" || m[1].Payload != "snap 2" {
		t.Fatalf("got %+v", m)
	}
}

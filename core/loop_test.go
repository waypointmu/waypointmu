// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

func fakeLoop(maxBatch int) (*Loop, *FakeClock) {
	clk := NewFakeClock(t0)
	return NewLoop(LoopOptions{Clock: clk, Workers: InlineWorkers, MaxBatch: maxBatch}), clk
}

func TestPostOrdering(t *testing.T) {
	l, _ := fakeLoop(0)
	var got []string
	for i := range 3 {
		for _, s := range []Source{1, 2} {
			l.Post(s, func() { got = append(got, fmt.Sprintf("%d:%d", s, i)) })
		}
	}
	l.RunUntilIdle()
	want := []string{"1:0", "2:0", "1:1", "2:1", "1:2", "2:2"} // per source in order, across sources by arrival
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestTimersAndBatchFairness(t *testing.T) {
	l, clk := fakeLoop(2)
	var got []string
	l.After(time.Second, func() { got = append(got, "timer") })
	for i := range 5 {
		l.Post(1, func() { got = append(got, fmt.Sprint(i)) })
	}
	clk.Advance(time.Second)
	cases := []struct {
		name string
		want []string
	}{
		{"timer first, then MaxBatch items", []string{"timer", "0", "1"}},
		{"next batch", []string{"timer", "0", "1", "2", "3"}},
		{"rest", []string{"timer", "0", "1", "2", "3", "4"}},
	}
	for _, c := range cases {
		if !l.Step() {
			t.Fatalf("%s: Step ran nothing", c.name)
		}
		if !slices.Equal(got, c.want) {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	if l.Step() {
		t.Fatal("Step ran work when idle")
	}
}

func TestTimerNotDueDoesNotRun(t *testing.T) {
	l, clk := fakeLoop(0)
	ran := false
	l.After(time.Second, func() { ran = true })
	clk.Advance(999 * time.Millisecond)
	l.RunUntilIdle()
	if ran {
		t.Fatal("timer ran early")
	}
	clk.Advance(time.Millisecond)
	l.RunUntilIdle()
	if !ran {
		t.Fatal("timer did not run when due")
	}
}

func TestEveryAndStop(t *testing.T) {
	l, clk := fakeLoop(0)
	n := 0
	id := l.Every(time.Second, func() { n++ })
	for range 3 {
		clk.Advance(time.Second)
		l.RunUntilIdle()
	}
	if n != 3 {
		t.Fatalf("Every ran %d times, want 3", n)
	}
	if !l.Stop(id) {
		t.Fatal("Stop of a pending Every timer returned false")
	}
	clk.Advance(5 * time.Second)
	l.RunUntilIdle()
	if n != 3 {
		t.Fatalf("Every ran after Stop: %d", n)
	}
	if l.Stop(id) {
		t.Fatal("second Stop returned true")
	}
	// a timer stopped by an earlier timer due in the same step does not run
	var b TimerID
	ranB := false
	l.After(time.Second, func() { l.Stop(b) })
	b = l.After(time.Second, func() { ranB = true })
	clk.Advance(time.Second)
	l.RunUntilIdle()
	if ranB {
		t.Fatal("timer stopped in the same step still ran")
	}
}

func TestDo(t *testing.T) {
	l, _ := fakeLoop(0)
	// inline when already on the loop
	inline := false
	l.Post(1, func() {
		if !l.OnLoop() {
			t.Error("OnLoop false inside posted work")
		}
		if err := l.Do(context.Background(), func() { inline = true }); err != nil {
			t.Error(err)
		}
		if !inline {
			t.Error("Do from the loop did not run inline")
		}
	})
	l.RunUntilIdle()
	if l.OnLoop() {
		t.Fatal("OnLoop true outside the loop")
	}
	// a cancelled context returns at once and skips fn
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ran := false
	if err := l.Do(ctx, func() { ran = true }); !errors.Is(err, context.Canceled) {
		t.Fatalf("Do with cancelled ctx: %v", err)
	}
	l.RunUntilIdle()
	if ran {
		t.Fatal("fn ran after its ctx was cancelled")
	}
}

func TestDoFromAnotherGoroutineWithRun(t *testing.T) {
	l := NewLoop(LoopOptions{})
	go l.Run(context.Background())
	x := 0
	if err := l.Do(context.Background(), func() { x = 42 }); err != nil || x != 42 {
		t.Fatalf("Do: %v x=%d", err, x)
	}
	l.Close()
	if err := l.Do(context.Background(), func() {}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Do after Close: %v", err)
	}
}

func TestPostAfterCloseDropped(t *testing.T) {
	l, _ := fakeLoop(0)
	ran := []string{}
	l.Post(1, func() { ran = append(ran, "before") })
	l.Close() // runs what was queued
	l.Post(1, func() { ran = append(ran, "after") })
	l.RunUntilIdle()
	if !slices.Equal(ran, []string{"before"}) {
		t.Fatalf("got %v", ran)
	}
}

func TestAsyncInline(t *testing.T) {
	l, _ := fakeLoop(0)
	var got string
	Async(l, 1, func(context.Context) (string, error) { return "fetched", nil }, func(v string, err error) {
		if !l.OnLoop() {
			t.Error("done not on the loop")
		}
		got = v
	})
	if got != "" {
		t.Fatal("done ran before the loop stepped")
	}
	l.RunUntilIdle()
	if got != "fetched" {
		t.Fatalf("got %q", got)
	}
}

func TestAsyncWorkersPostBack(t *testing.T) {
	l := NewLoop(LoopOptions{})
	go l.Run(context.Background())
	defer l.Close()
	var wg sync.WaitGroup
	results := make(chan string, 2)
	for _, k := range []Kind{KindNetwork, KindStore} {
		wg.Add(1)
		AsyncKind(l, k, 1, func(context.Context) (int, error) { return int(k), errors.New("e") }, func(v int, err error) {
			defer wg.Done()
			results <- fmt.Sprintf("%d %v %v", v, err, l.OnLoop())
		})
	}
	wg.Wait()
	close(results)
	var got []string
	for r := range results {
		got = append(got, r)
	}
	slices.Sort(got)
	if want := []string{"0 e true", "1 e true"}; !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestInbox(t *testing.T) {
	l, _ := fakeLoop(0)
	var batches [][]int
	in := NewInbox(l, 7, 3, func(b []int) { batches = append(batches, b) })
	select {
	case <-in.Ready():
	default:
		t.Fatal("Ready not closed while the inbox is not full")
	}
	if !in.Put(1) || !in.Put(2) {
		t.Fatal("Put below cap returned false")
	}
	if in.Put(3) {
		t.Fatal("Put at cap returned true")
	}
	if in.Put(4) {
		t.Fatal("Put over cap returned true")
	}
	ready := in.Ready()
	select {
	case <-ready:
		t.Fatal("Ready closed while full")
	default:
	}
	l.RunUntilIdle()
	select {
	case <-ready:
	default:
		t.Fatal("Ready not closed after the inbox drained")
	}
	if len(batches) != 1 || !slices.Equal(batches[0], []int{1, 2, 3, 4}) {
		t.Fatalf("batches %v: values over cap must be kept, delivered in one batch", batches)
	}
	in.Put(5)
	l.RunUntilIdle()
	if len(batches) != 2 || !slices.Equal(batches[1], []int{5}) {
		t.Fatalf("batches %v", batches)
	}
}

func TestWatchdog(t *testing.T) {
	cases := []struct {
		name               string
		lim                CallLimits
		run                time.Duration
		wantSoft, wantHard bool
	}{
		{"in time", DefaultLimits.Handler, 50 * time.Millisecond, false, false},
		{"soft overrun", DefaultLimits.Handler, 500 * time.Millisecond, true, false},
		{"hard overrun", DefaultLimits.Handler, 2 * time.Second, true, true},
		{"alias under 5s", DefaultLimits.Alias, 4 * time.Second, false, false},
		{"load over 5s", DefaultLimits.Load, 6 * time.Second, false, true},
		{"TF has no clock", DefaultLimits.TF, time.Hour, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l, clk := fakeLoop(0)
			interrupted, softs := 0, 0
			call := l.Watchdog().Begin("trigger hp", c.lim, func() { interrupted++ }, func() { softs++ })
			clk.Advance(c.run)
			hard := call.End()
			clk.Advance(time.Hour) // nothing fires after End
			if hard != c.wantHard || (interrupted == 1) != c.wantHard || interrupted > 1 {
				t.Fatalf("hard=%v interrupted=%d, want %v", hard, interrupted, c.wantHard)
			}
			if call.SoftOverrun() != c.wantSoft || (softs == 1) != c.wantSoft {
				t.Fatalf("soft=%v softs=%d, want %v", call.SoftOverrun(), softs, c.wantSoft)
			}
		})
	}
}

func TestCloseLeavesNoGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	l := NewLoop(LoopOptions{})
	go l.Run(context.Background())
	done := make(chan struct{})
	AsyncKind(l, KindStore, 1, func(context.Context) (int, error) { return 1, nil }, func(int, error) { close(done) })
	<-done
	l.After(time.Hour, func() {})
	l.Close()
	for range 1000 { // goroutines that have returned may take a few scheduling rounds to be reaped
		if runtime.NumGoroutine() <= before {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("goroutines: %d before, %d after Close", before, runtime.NumGoroutine())
}

func TestRunStopsOnContext(t *testing.T) {
	l := NewLoop(LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- l.Run(ctx) }()
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned %v", err)
	}
}

func TestRunFiresTimersWithFakeClock(t *testing.T) {
	clk := NewFakeClock(t0)
	l := NewLoop(LoopOptions{Clock: clk, Workers: InlineWorkers})
	fired := make(chan struct{})
	ready := make(chan struct{})
	l.Post(1, func() {
		l.After(time.Second, func() { close(fired) })
		close(ready)
	})
	go l.Run(context.Background())
	<-ready
	// Run waits on a clock timer for the next due time; advance until it fires
	for {
		select {
		case <-fired:
			l.Close()
			return
		default:
			clk.Advance(time.Second)
			runtime.Gosched()
		}
	}
}

func TestInboxFlushDeliversNowAndReleasesProducer(t *testing.T) {
	l := NewLoop(LoopOptions{Clock: NewFakeClock(time.Unix(0, 0)), Workers: InlineWorkers})
	var got []int
	in := NewInbox(l, 1, 2, func(b []int) { got = append(got, b...) })
	in.Put(1)
	if in.Put(2) {
		t.Fatal("Put at cap reported ok")
	}
	ready := in.Ready()
	in.Flush()
	select {
	case <-ready:
	default:
		t.Fatal("Flush did not release the producer")
	}
	if len(got) != 2 {
		t.Fatalf("Flush delivered %v", got)
	}
	l.RunUntilIdle() // the posted flush finds nothing left
	if len(got) != 2 {
		t.Fatalf("values delivered twice: %v", got)
	}
}

// Close racing a Run that has not started yet must neither panic nor lose queued work.
func TestCloseRacingRunStart(t *testing.T) {
	for i := 0; i < 500; i++ {
		l := NewLoop(LoopOptions{})
		ran := make(chan struct{}, 1)
		l.Post(1, func() { ran <- struct{}{} })
		go l.Run(context.Background())
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ran:
		default:
			t.Fatalf("iteration %d: queued work was lost", i)
		}
	}
}

// An interrupt must never run after End has returned: it would hit the runtime's next call.
func TestWatchdogNoInterruptAfterEnd(t *testing.T) {
	clk := NewFakeClock(time.Unix(0, 0))
	l := NewLoop(LoopOptions{Clock: clk, Workers: InlineWorkers})
	defer l.Close()
	for i := 0; i < 200; i++ {
		var ended atomic.Bool
		var late atomic.Bool
		c := l.Watchdog().Begin("t", CallLimits{Hard: time.Millisecond}, func() {
			if ended.Load() {
				late.Store(true)
			}
		}, nil)
		done := make(chan struct{})
		go func() { clk.Advance(time.Millisecond); close(done) }()
		c.End()
		ended.Store(true)
		<-done
		if late.Load() {
			t.Fatalf("iteration %d: interrupt ran after End returned", i)
		}
	}
}

// A producer waiting on Ready of a full inbox is released when the loop closes, and Put after
// Close refuses at once.
func TestCloseReleasesFullInbox(t *testing.T) {
	l, _ := fakeLoop(0)
	in := NewInbox(l, 7, 2, func([]int) {})
	in.Put(1)
	if in.Put(2) {
		t.Fatal("Put at the cap reported ok")
	}
	ready := in.Ready()
	select {
	case <-ready:
		t.Fatal("Ready closed before a drain or Close")
	default:
	}
	// Close drains (delivering the batch) and must leave every waiter released.
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	default:
		t.Fatal("producer still waiting on Ready after Close")
	}
	if in.Put(3) {
		t.Fatal("Put after Close reported ok")
	}
	select {
	case <-in.Ready():
	default:
		t.Fatal("Ready not closed after Close")
	}
}

// An inbox that fills up after Close (a reader that has not noticed yet) is released at once.
func TestInboxFullAfterCloseIsReleased(t *testing.T) {
	l, _ := fakeLoop(0)
	in := NewInbox(l, 7, 1, func([]int) {})
	l.Close()
	in.Put(1)
	select {
	case <-in.Ready():
	default:
		t.Fatal("Ready blocks after Close")
	}
}

// Do must not hang when Close runs between its closed check and its Post, with no Run.
func TestDoClosedBetweenCheckAndPost(t *testing.T) {
	l := NewLoop(LoopOptions{})
	testHookDoBeforePost = func() { l.Close() } // Close drains an empty queue; Do's Post is dropped
	defer func() { testHookDoBeforePost = nil }()
	errc := make(chan error, 1)
	go func() { errc <- l.Do(context.Background(), func() {}) }()
	select {
	case err := <-errc:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("Do returned %v, want ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Do hangs after Close without Run")
	}
}

// Do must not hang when Close ran before Run ever started and ctx has no deadline.
func TestDoAfterCloseWithoutRun(t *testing.T) {
	for i := 0; i < 200; i++ {
		l := NewLoop(LoopOptions{})
		errc := make(chan error, 1)
		go func() { errc <- l.Do(context.Background(), func() {}) }()
		l.Close()
		select {
		case err := <-errc:
			if err != nil && !errors.Is(err, ErrClosed) {
				t.Fatalf("iteration %d: Do returned %v", i, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("iteration %d: Do hangs after Close without Run", i)
		}
	}
}

// An Every timer that falls far behind runs once, then keeps its period from that run.
func TestEveryCoalescesMissedTicks(t *testing.T) {
	l, clk := fakeLoop(0)
	n := 0
	l.Every(time.Second, func() { n++ })
	clk.Advance(10 * time.Second) // ten periods pass with the loop busy elsewhere
	l.RunUntilIdle()
	if n != 1 {
		t.Fatalf("Every ran %d times after falling behind, want 1 (coalesced)", n)
	}
	clk.Advance(999 * time.Millisecond)
	l.RunUntilIdle()
	if n != 1 {
		t.Fatalf("next tick ran early: %d", n)
	}
	clk.Advance(time.Millisecond)
	l.RunUntilIdle()
	if n != 2 {
		t.Fatalf("next tick did not keep the period from the coalesced run: %d", n)
	}
}

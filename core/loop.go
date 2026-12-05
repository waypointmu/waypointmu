// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Source identifies who posted work. Work from one source runs in the order it was posted.
type Source uint32

// TimerID names a loop timer.
type TimerID uint64

// ErrClosed is returned by Do once the loop is closed.
var ErrClosed = errors.New("core: loop closed")

// InlineWorkers, as LoopOptions.Workers, runs Async work on the loop's next step instead of on
// worker goroutines, so tests need no real goroutines.
const InlineWorkers = -1

// LoopOptions configures a Loop. The zero value is ready to use.
type LoopOptions struct {
	Clock Clock // RealClock by default; FakeClock in tests
	// Workers is the size of each worker pool (network, store/files); default 2. InlineWorkers runs work on the loop.
	Workers int
	// MaxBatch is how many posted items run between timer checks (default 64).
	MaxBatch int
	Logger   *slog.Logger
}

type item struct {
	src Source
	fn  func()
}

// Loop runs work on one goroutine. Every value that scripts can see is owned by it.
type Loop struct {
	clock    Clock
	maxBatch int
	log      *slog.Logger

	mu      sync.Mutex
	queue   []item
	timers  timerHeap
	byID    map[TimerID]*loopTimer
	nextID  TimerID
	closed  bool
	running bool
	wake    chan struct{}

	owner    atomic.Uint64 // goroutine number of the loop while Run, Step or RunUntilIdle runs
	done     chan struct{} // closed when Run returns
	shutdown chan struct{} // closed when Close has run the queued work, whether or not Run ever ran

	full map[releaser]struct{} // inboxes over their cap, released by Close

	workers *workerPools
	watch   *Watchdog

	cur *Context // the context running on the loop now (Context.Enter); only the loop goroutine touches it
}

// NewLoop starts nothing; Run does (worker pools start here, unless InlineWorkers).
func NewLoop(opts LoopOptions) *Loop {
	if opts.Clock == nil {
		opts.Clock = RealClock{}
	}
	if opts.MaxBatch <= 0 {
		opts.MaxBatch = 64
	}
	if opts.Workers == 0 {
		opts.Workers = 2
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	l := &Loop{
		clock:    opts.Clock,
		maxBatch: opts.MaxBatch,
		log:      opts.Logger,
		byID:     map[TimerID]*loopTimer{},
		wake:     make(chan struct{}, 1),
		done:     make(chan struct{}),
		shutdown: make(chan struct{}),
		full:     map[releaser]struct{}{},
	}
	if opts.Workers != InlineWorkers {
		l.workers = newWorkerPools(opts.Workers)
	}
	l.watch = newWatchdog(l.clock, l.log)
	return l
}

// Clock returns the loop's clock.
func (l *Loop) Clock() Clock { return l.clock }

// Watchdog returns the loop's call watchdog.
func (l *Loop) Watchdog() *Watchdog { return l.watch }

// CurrentContext is the execution context running on the loop now (nil: none, main itself). Call
// it on the loop goroutine.
func (l *Loop) CurrentContext() *Context { return l.cur }

// OnLoop reports whether the caller is the loop goroutine.
func (l *Loop) OnLoop() bool {
	o := l.owner.Load()
	return o != 0 && o == goid()
}

// Post queues fn and returns at once. It never blocks: the queue is unbounded, and sources that
// can flood are capped by their own Inbox. After Close, Post drops fn.
func (l *Loop) Post(src Source, fn func()) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.queue = append(l.queue, item{src, fn})
	l.mu.Unlock()
	l.signal()
}

func (l *Loop) signal() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Do runs fn on the loop and waits for it, or for ctx. Called on the loop, it runs fn inline.
// If ctx ends before fn has started, fn is skipped; once started it runs to completion.
//
// With -tags ctxcheck, Do on the loop from inside a context (a context waiting on main) returns
// ErrContextWait (24 section 2.4).
func (l *Loop) Do(ctx context.Context, fn func()) error {
	if l.OnLoop() {
		if CtxCheck && l.cur != nil {
			return fmt.Errorf("%w: %s called Loop.Do", ErrContextWait, l.cur.ID())
		}
		fn()
		return nil
	}
	l.mu.Lock()
	closed := l.closed
	l.mu.Unlock()
	if closed {
		return ErrClosed
	}
	if testHookDoBeforePost != nil {
		testHookDoBeforePost()
	}
	var state atomic.Int32 // 0 waiting, 1 started, 2 abandoned
	finished := make(chan struct{})
	l.Post(0, func() {
		if !state.CompareAndSwap(0, 1) {
			return
		}
		defer close(finished)
		fn()
	})
	select {
	case <-finished:
		return nil
	case <-ctx.Done():
		if state.CompareAndSwap(0, 2) {
			return ctx.Err()
		}
		<-finished // already running: wait for it, so the caller never races fn
		return nil
	case <-l.done:
		if state.CompareAndSwap(0, 2) {
			return ErrClosed
		}
		<-finished
		return nil
	case <-l.shutdown:
		// Close ran the queued work without Run (or after it): fn either ran then or was dropped.
		if state.CompareAndSwap(0, 2) {
			return ErrClosed
		}
		<-finished
		return nil
	}
}

// After runs fn on the loop once d has elapsed.
func (l *Loop) After(d time.Duration, fn func()) TimerID { return l.addTimer(d, 0, fn) }

// Every runs fn on the loop every d, the first time after d. Missed ticks are coalesced: a timer
// that falls behind runs once and then keeps its period from that run, never back to back.
func (l *Loop) Every(d time.Duration, fn func()) TimerID {
	if d <= 0 {
		panic("core: Every needs a positive interval")
	}
	return l.addTimer(d, d, fn)
}

// Stop cancels a timer. It reports whether the timer was still pending.
func (l *Loop) Stop(id TimerID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.byID[id]
	if !ok {
		return false
	}
	delete(l.byID, id)
	t.stopped = true
	if t.index >= 0 {
		heap.Remove(&l.timers, t.index)
	}
	return true
}

func (l *Loop) addTimer(d, every time.Duration, fn func()) TimerID {
	l.mu.Lock()
	l.nextID++
	t := &loopTimer{id: l.nextID, due: l.clock.Now().Add(d), every: every, fn: fn, seq: uint64(l.nextID)}
	l.byID[t.id] = t
	heap.Push(&l.timers, t)
	l.mu.Unlock()
	l.signal()
	return t.id
}

// step runs every due timer, then up to MaxBatch posted items. It reports whether it ran anything.
func (l *Loop) step() bool {
	ran := l.runDueTimers()
	l.mu.Lock()
	n := min(len(l.queue), l.maxBatch)
	batch := make([]item, n)
	copy(batch, l.queue[:n])
	l.queue = l.queue[n:]
	if len(l.queue) == 0 {
		l.queue = nil
	}
	l.mu.Unlock()
	for _, it := range batch {
		it.fn()
	}
	return ran || n > 0
}

func (l *Loop) runDueTimers() bool {
	now := l.clock.Now()
	var due []*loopTimer
	l.mu.Lock()
	for len(l.timers) > 0 && !l.timers[0].due.After(now) {
		t := heap.Pop(&l.timers).(*loopTimer)
		t.index = -1
		due = append(due, t)
		if t.every > 0 {
			l.nextID++
			t.seq = uint64(l.nextID)
			t.due = t.due.Add(t.every)
			if !t.due.After(now) {
				// fallen behind (a long step, a suspended machine): run once now and keep the
				// period from here instead of firing every missed tick back to back
				t.due = now.Add(t.every)
			}
			heap.Push(&l.timers, t)
		}
		// a one-shot stays in byID until it has run, so a timer earlier in this batch can Stop it
	}
	l.mu.Unlock()
	for _, t := range due {
		l.mu.Lock()
		stopped := t.stopped // a timer earlier in this batch may have stopped it
		l.mu.Unlock()
		if !stopped {
			t.fn()
		}
		if t.every == 0 {
			l.mu.Lock()
			delete(l.byID, t.id)
			l.mu.Unlock()
		}
	}
	return len(due) > 0
}

// nextDue reports the time until the earliest timer, and whether there is one.
func (l *Loop) nextDue() (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.timers) == 0 {
		return 0, false
	}
	return l.timers[0].due.Sub(l.clock.Now()), true
}

func (l *Loop) idle() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.queue) == 0
}

func (l *Loop) claim() func() {
	release, ok := l.tryClaim()
	if !ok {
		panic("core: the loop is already running")
	}
	return release
}

// tryClaim makes the caller the loop goroutine, or reports false if another goroutine is.
// It also reports whether the loop was closed at that moment.
func (l *Loop) tryClaim() (func(), bool) {
	l.mu.Lock()
	if l.running {
		l.mu.Unlock()
		return nil, false
	}
	l.running = true
	l.mu.Unlock()
	l.owner.Store(goid())
	return func() {
		l.owner.Store(0)
		l.mu.Lock()
		l.running = false
		l.mu.Unlock()
	}, true
}

// Run processes work until ctx ends or Close is called. Call it on the goroutine that becomes the
// loop. After Close it runs what was queued before returning.
func (l *Loop) Run(ctx context.Context) error {
	release, ok := l.tryClaim()
	if !ok {
		l.mu.Lock()
		closed := l.closed
		l.mu.Unlock()
		if closed {
			return nil // Close is draining the queue on its own goroutine; nothing is left for Run
		}
		panic("core: the loop is already running")
	}
	defer close(l.done)
	defer release()
	for {
		for l.step() {
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		l.mu.Lock()
		closed := l.closed
		l.mu.Unlock()
		if closed && l.idle() {
			return nil
		}
		var timerC <-chan time.Time
		var t Timer
		if d, ok := l.nextDue(); ok {
			t = l.clock.NewTimer(d)
			timerC = t.C()
		}
		select {
		case <-ctx.Done():
		case <-l.wake:
		case <-timerC:
		}
		if t != nil {
			t.Stop()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// Step runs exactly one iteration (due timers, then up to MaxBatch items) on the calling goroutine.
// It reports whether it ran anything. For tests; not while Run is running.
func (l *Loop) Step() bool {
	defer l.claim()()
	return l.step()
}

// RunUntilIdle runs iterations until no work is queued and no timer is due. For tests; not while
// Run is running.
func (l *Loop) RunUntilIdle() {
	defer l.claim()()
	for l.step() {
	}
}

// Close stops accepting work, runs what is queued, stops the worker pools and waits for them,
// and waits for Run to return if it is running.
func (l *Loop) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	running := l.running
	l.mu.Unlock()
	if l.workers != nil {
		l.workers.close() // results of jobs still running are dropped by Post
	}
	l.signal()
	if !running {
		if release, ok := l.tryClaim(); ok {
			for l.step() {
			}
			release()
		} else {
			running = true // Run started between our check and our claim: it drains and returns
		}
	}
	if running {
		<-l.done
	}
	l.mu.Lock()
	full := l.full
	l.full = nil
	l.mu.Unlock()
	for in := range full {
		in.release() // producers waiting on Ready must not wait for a loop that is gone
	}
	close(l.shutdown)
	l.watch.close()
	return nil
}

// testHookDoBeforePost runs between Do's closed check and its Post (tests only).
var testHookDoBeforePost func()

// releaser is an Inbox, type-erased so the loop can release every full one on Close.
type releaser interface{ release() }

// trackFull records an inbox that went over its cap; after Close it is released at once.
func (l *Loop) trackFull(in releaser) {
	l.mu.Lock()
	if l.full == nil { // Close has already released the others
		l.mu.Unlock()
		in.release()
		return
	}
	l.full[in] = struct{}{}
	l.mu.Unlock()
}

func (l *Loop) untrackFull(in releaser) {
	l.mu.Lock()
	if l.full != nil {
		delete(l.full, in)
	}
	l.mu.Unlock()
}

func (l *Loop) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

type loopTimer struct {
	id      TimerID
	due     time.Time
	every   time.Duration
	fn      func()
	seq     uint64
	index   int
	stopped bool
}

type timerHeap []*loopTimer

func (h timerHeap) Len() int { return len(h) }
func (h timerHeap) Less(i, j int) bool {
	if !h[i].due.Equal(h[j].due) {
		return h[i].due.Before(h[j].due)
	}
	return h[i].seq < h[j].seq
}
func (h timerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}
func (h *timerHeap) Push(x any) {
	t := x.(*loopTimer)
	t.index = len(*h)
	*h = append(*h, t)
}
func (h *timerHeap) Pop() any {
	old := *h
	t := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	return t
}

// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"sort"
	"sync"
	"time"
)

// Clock is the engine's only source of time. Loop-owned packages never call time.Now.
type Clock interface {
	Now() time.Time
	// NewTimer returns a timer whose channel receives once d has elapsed.
	NewTimer(d time.Duration) Timer
	// AfterFunc calls f, on its own goroutine or (FakeClock) on the Advance caller's, once d has elapsed.
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is a pending clock event. C is nil for timers made by AfterFunc.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// RealClock is wall-clock time.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }

func (RealClock) NewTimer(d time.Duration) Timer { return realTimer{t: time.NewTimer(d)} }

func (RealClock) AfterFunc(d time.Duration, f func()) Timer {
	return realTimer{t: time.AfterFunc(d, f)}
}

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time { return r.t.C }
func (r realTimer) Stop() bool          { return r.t.Stop() }

// FakeClock only moves when Advance is called. Timers due by then fire in due order.
//
// With Run live on another goroutine, prefer Step/RunUntilIdle. If a test must drive a running loop,
// advance until the expected effect is observed rather than a fixed number of times: Run reads the
// clock to compute its next timer and then creates it, so Advance calls landing in between can leave
// that timer due after the last Advance.
type FakeClock struct {
	mu      sync.Mutex
	now     time.Time
	seq     uint64
	waiters []*fakeTimer
}

// NewFakeClock returns a clock reading t.
func NewFakeClock(t time.Time) *FakeClock { return &FakeClock{now: t} }

type fakeTimer struct {
	c   *FakeClock
	due time.Time
	seq uint64
	ch  chan time.Time
	fn  func()
}

func (f *FakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *FakeClock) NewTimer(d time.Duration) Timer {
	return f.add(d, make(chan time.Time, 1), nil)
}

func (f *FakeClock) AfterFunc(d time.Duration, fn func()) Timer { return f.add(d, nil, fn) }

func (f *FakeClock) add(d time.Duration, ch chan time.Time, fn func()) *fakeTimer {
	f.mu.Lock()
	f.seq++
	t := &fakeTimer{c: f, due: f.now.Add(d), seq: f.seq, ch: ch, fn: fn}
	if d > 0 {
		f.waiters = append(f.waiters, t)
		f.mu.Unlock()
		return t
	}
	now := f.now
	f.mu.Unlock()
	// already due: deliver now, as time.NewTimer(0) and time.AfterFunc(0, f) do
	if ch != nil {
		ch <- now
	} else {
		fn()
	}
	return t
}

// Advance moves the clock forward by d and fires every timer due by then, in due order.
// AfterFunc callbacks run on the caller's goroutine before Advance returns.
func (f *FakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	sort.Slice(f.waiters, func(i, j int) bool {
		a, b := f.waiters[i], f.waiters[j]
		if !a.due.Equal(b.due) {
			return a.due.Before(b.due)
		}
		return a.seq < b.seq
	})
	var due []*fakeTimer
	keep := f.waiters[:0]
	for _, t := range f.waiters {
		if !t.due.After(f.now) {
			due = append(due, t)
		} else {
			keep = append(keep, t)
		}
	}
	f.waiters = keep
	now := f.now
	f.mu.Unlock()
	for _, t := range due {
		if t.ch != nil {
			select {
			case t.ch <- now:
			default:
			}
			continue
		}
		t.fn()
	}
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }

func (t *fakeTimer) Stop() bool {
	f := t.c
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, w := range f.waiters {
		if w == t {
			f.waiters = append(f.waiters[:i], f.waiters[i+1:]...)
			return true
		}
	}
	return false
}

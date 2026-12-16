// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"testing"
	"time"
)

// jumpClock reads a clock that moves step at each poll (a script that runs) and that a host
// function can move by a whole stall (a frozen or throttled page).
type jumpClock struct {
	now  time.Time
	step time.Duration
}

func (c *jumpClock) Now() time.Time { c.now = c.now.Add(c.step); return c.now }

func polledVM(t *testing.T, c *jumpClock, hard time.Duration) (vm, deadlineVM) {
	t.Helper()
	old := pollDeadline
	pollDeadline = true
	t.Cleanup(func() { pollDeadline = old })
	v, err := gqEngine{}.newVM()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	if err := v.Host("stall", func(args []any) (any, error) {
		c.now = c.now.Add(time.Duration(args[0].(float64)) * time.Millisecond)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	dv := v.(deadlineVM)
	dv.SetDeadline(c.Now().Add(hard), c.Now)
	return v, dv
}

// A stall in the middle of a call (the clock jumps by far more than the hard limit) is not time the
// script ran: the call completes and no deadline hit is reported.
func TestPolledDeadlineIgnoresClockJump(t *testing.T) {
	c := &jumpClock{now: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), step: 10 * time.Microsecond}
	v, dv := polledVM(t, c, time.Second)
	if err := v.Eval(`globalThis.f = () => { let n = 0; for (let k = 0; k < 4; k++) { for (let i = 0; i < 20000; i++) n += i; stall(60000); } return n; }`); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call("f"); err != nil {
		t.Fatalf("a call that straddled a stall was stopped: %v", err)
	}
	if dv.EndDeadline() {
		t.Fatal("deadline hit reported for a stall")
	}
}

// A runaway loop is still stopped at its hard limit of running time, also when stalls are in it.
func TestPolledDeadlineStillStopsRunaway(t *testing.T) {
	for _, stalls := range []bool{false, true} {
		c := &jumpClock{now: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), step: time.Millisecond}
		v, dv := polledVM(t, c, time.Second)
		src := `globalThis.f = () => { for (;;) {} }`
		if stalls {
			src = `globalThis.f = () => { let n = 0; for (;;) { if (++n % 50000 === 0) stall(60000); } }`
		}
		if err := v.Eval(src); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Call("f"); err == nil {
			t.Fatalf("stalls=%v: runaway was not stopped", stalls)
		}
		if !dv.EndDeadline() {
			t.Fatalf("stalls=%v: deadline hit not reported", stalls)
		}
	}
}

// A long gap between polls counts only up to maxPollGap, so a stall is not free forever: a call whose
// every poll is separated by a gap is stopped once the capped gaps add up to the limit.
func TestPolledDeadlineCapsGaps(t *testing.T) {
	c := &jumpClock{now: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), step: time.Microsecond}
	v, dv := polledVM(t, c, time.Second)
	if err := v.Eval(`globalThis.f = () => { for (;;) { stall(5000); for (let i = 0; i < 5000; i++) {} } }`); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call("f"); err == nil || !dv.EndDeadline() {
		t.Fatalf("a loop made of stalls was not stopped: %v", err)
	}
}

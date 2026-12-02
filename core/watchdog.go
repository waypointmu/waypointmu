// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// CallLimits bound one call into a language. Zero means no limit.
type CallLimits struct {
	Soft time.Duration // overrun is logged
	Hard time.Duration // overrun interrupts the call
}

// DefaultLimits are the defaults from the decisions record (docs/design/02-concurrency.md,
// "Script calls and interruption"). Callers pick one per call; any can be overridden per world.
var DefaultLimits = struct {
	TF, Handler, Alias, Load CallLimits
}{
	TF:      CallLimits{},                                                // no wall clock: gtfparser's max_iter/max_recur only
	Handler: CallLimits{Soft: 100 * time.Millisecond, Hard: time.Second}, // Lua/JS trigger, event, timer, widget handlers
	Alias:   CallLimits{Hard: 5 * time.Second},                           // Lua/JS alias handlers for typed input
	Load:    CallLimits{Hard: 5 * time.Second},                           // package or script load
}

// Watchdog times calls into language runtimes and interrupts the ones that overrun.
type Watchdog struct {
	clock Clock
	log   *slog.Logger

	mu     sync.Mutex
	calls  map[*Call]struct{}
	closed bool
}

func newWatchdog(c Clock, log *slog.Logger) *Watchdog {
	return &Watchdog{clock: c, log: log, calls: map[*Call]struct{}{}}
}

// Call is one timed call. End it when the call returns.
type Call struct {
	w    *Watchdog
	name string
	soft atomic.Bool
	hard atomic.Bool

	// mu orders End against the overrun callbacks: once End returns, interrupt is never called,
	// so an interrupt aimed at this call cannot land on the runtime's next call.
	mu     sync.Mutex
	ended  bool
	timers []Timer
}

// Begin starts timing a call. interrupt must be safe to call from any goroutine (QuickJS's
// interrupt flag, a cancel func for gopher-lua's context); it is called at most once, on a hard
// overrun, and never after End has returned; it must be quick and must not call End. onSoft, if not
// nil, is called once on a soft overrun, after the overrun is logged.
func (w *Watchdog) Begin(name string, lim CallLimits, interrupt func(), onSoft func()) *Call {
	c := &Call{w: w, name: name}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return c
	}
	w.calls[c] = struct{}{}
	w.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if lim.Soft > 0 {
		c.timers = append(c.timers, w.clock.AfterFunc(lim.Soft, func() {
			c.mu.Lock()
			fire := !c.ended && c.soft.CompareAndSwap(false, true)
			c.mu.Unlock()
			if !fire {
				return
			}
			w.log.Warn("script call over its soft limit", "call", name, "limit", lim.Soft)
			if onSoft != nil {
				onSoft()
			}
		}))
	}
	if lim.Hard > 0 && interrupt != nil {
		c.timers = append(c.timers, w.clock.AfterFunc(lim.Hard, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.ended || !c.hard.CompareAndSwap(false, true) {
				return
			}
			w.log.Warn("script call interrupted at its hard limit", "call", name, "limit", lim.Hard)
			interrupt() // under mu: End cannot return while it runs
		}))
	}
	return c
}

// End stops timing. It reports whether the call ran over its hard limit (and was interrupted).
func (c *Call) End() (interrupted bool) {
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		return c.hard.Load()
	}
	c.ended = true
	timers := c.timers
	c.mu.Unlock()
	for _, t := range timers {
		t.Stop()
	}
	c.w.mu.Lock()
	delete(c.w.calls, c)
	c.w.mu.Unlock()
	return c.hard.Load()
}

// SoftOverrun reports whether the call ran over its soft limit.
func (c *Call) SoftOverrun() bool { return c.soft.Load() }

func (w *Watchdog) close() {
	w.mu.Lock()
	calls := make([]*Call, 0, len(w.calls))
	for c := range w.calls {
		calls = append(calls, c)
	}
	w.closed = true
	w.mu.Unlock()
	for _, c := range calls {
		c.End()
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// CallLimits bound one call into a language. Zero means no limit.
type CallLimits struct {
	Soft time.Duration // overrun is logged
	Hard time.Duration // overrun interrupts the call
}

// DefaultLimits are the per-kind wall-clock limits derived from DefaultScriptLimits
// (decision C7; docs/design/06-preferences-security.md). Use ScriptLimits.CallLimits for
// configured values; DefaultLimits is what an unconfigured caller gets.
var DefaultLimits = DefaultScriptLimits().CallLimits()

// Watchdog times calls into language runtimes and interrupts the ones that overrun.
type Watchdog struct {
	clock Clock
	log   *slog.Logger

	mu     sync.Mutex
	calls  map[*Call]struct{}
	closed bool

	stats    map[statKey]*CallStat // timing.go
	observer func(CallDone)
}

func newWatchdog(c Clock, log *slog.Logger) *Watchdog {
	return &Watchdog{clock: c, log: log, calls: map[*Call]struct{}{}}
}

// Call is one timed call. End it when the call returns.
type Call struct {
	w         *Watchdog
	name      string
	ctx       string
	started   time.Time
	interrupt func()
	soft      atomic.Bool
	hard      atomic.Bool
	stopped   atomic.Bool
	step      string        // SetStep
	softLim   time.Duration // lim.Soft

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
	return w.BeginIn("", name, lim, interrupt, onSoft)
}

// BeginIn is Begin for a call made in an execution context ("tf", "world:Achaea", "ext:id";
// docs/design/24-execution-contexts.md): Running finds it there and Stop can interrupt it.
func (w *Watchdog) BeginIn(ctx, name string, lim CallLimits, interrupt func(), onSoft func()) *Call {
	c := &Call{w: w, name: name, ctx: ctx, started: w.clock.Now(), interrupt: interrupt, softLim: lim.Soft}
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
	closed := c.w.closed
	delete(c.w.calls, c)
	c.w.mu.Unlock()
	if !closed {
		c.w.record(c)
	}
	return c.hard.Load()
}

// MarkHard records that the call ran over its hard limit and was stopped by the engine itself, not by
// the timer: on single-threaded js/wasm the timer goroutine cannot run while a script spins, so the
// engine polls the deadline and the runtime tells the watchdog afterwards. From here End reports the
// call as interrupted, as if the timer had fired. It reports whether this call newly became one.
func (c *Call) MarkHard() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended || !c.hard.CompareAndSwap(false, true) {
		return false
	}
	c.w.log.Warn("script call interrupted at its hard limit", "call", c.name)
	return true
}

// Stop interrupts the call now, as a hard overrun would ("Stop this script", 24 section 3.7). It is
// safe from any goroutine and reports whether the call was still running and could be
// interrupted. Stopped then reports true, so the runtime can name the cause.
func (c *Call) Stop() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended || c.interrupt == nil || !c.stopped.CompareAndSwap(false, true) {
		return false
	}
	c.w.log.Info("script call stopped by the user", "call", c.name, "ctx", c.ctx)
	c.interrupt() // under mu: End cannot return while it runs
	return true
}

// Stopped reports whether Stop interrupted the call.
func (c *Call) Stopped() bool { return c != nil && c.stopped.Load() }

// Name is the call's name ("lua:pkg/foo").
func (c *Call) Name() string { return c.name }

// Ctx is the execution context the call runs in ("" when not given).
func (c *Call) Ctx() string { return c.ctx }

// Started is when the call began.
func (c *Call) Started() time.Time { return c.started }

// Running lists the calls in flight in the context ctx ("" = all), oldest first.
func (w *Watchdog) Running(ctx string) []*Call {
	w.mu.Lock()
	out := make([]*Call, 0, len(w.calls))
	for c := range w.calls {
		if ctx == "" || c.ctx == ctx {
			out = append(out, c)
		}
	}
	w.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].started.Before(out[j].started) })
	return out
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

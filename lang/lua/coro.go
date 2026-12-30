// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/debug"
)

// Every call the engine makes into Lua (a trigger, alias, key, timer, event handler, a script or
// package's load code, the console) runs as the body of a coroutine, so a script can suspend
// without holding the engine loop. This is the engine's general suspend-and-resume primitive
// (docs/design/03-go-client-api.md, "Suspending a script"): a Go function calls Runtime.Suspend
// and returns what it returns; the coroutine yields; the loop goes on with every world, script,
// input and display; whoever holds the Suspension resumes it on the loop when what it awaits
// completes (a timer, an event, a worker's result, later a message from another world lane), and
// the waiting call returns the values it is resumed with, the script's locals intact. Its users:
// Mudlet's wait(ms), waitForEvent outside test mode, wpmu.sleep(ms) and wpmu.http.get's
// synchronous form (wpmu.http.fetch). JavaScript's equivalent is a promise (lang/js).
//
// A suspension is refused with a Lua error, never served by sleeping, where the coroutine cannot
// yield: under pcall, a metamethod, a generic-for iterator, a sort comparator or gsub's function
// (Lua 5.1 refuses the same), in a call nested inside another script's call (raiseEvent's
// handlers), in a coroutine the script made itself, and in calls whose answer is needed at once (a
// Lua trigger condition). A script whose owner is unloaded or disabled, whose item was deleted, or
// whose world closed or reloaded while it is suspended is never resumed: the suspension is
// cancelled (its OnEnd runs) and the coroutine is collected.
//
// Limits (core.ScriptLimits): script_max_waits scripts suspended at once in a world,
// script_max_waits_package per package (owner), script_max_wait_time suspended in all by one
// script run. Every resumption runs under a fresh budget and the watchdog, as a call does.

// coState is one script run: the coroutine and what the call acts for.
type coState struct {
	th     *glua.LState
	owner  string
	world  string
	live   bool
	lim    core.CallLimits
	alive  func() bool // nil: alive as long as its owner is loaded
	noWait bool        // the caller needs the answer at once (a Lua trigger condition)
	quiet  bool        // the caller shows the error itself (the DevTools Console): not logged too
	why    string      // the refusal when noWait
	waited time.Duration

	// while suspended
	w *Suspension
}

// Suspension is a suspended script: its coroutine waits for Resume or its timeout.
type Suspension struct {
	r       *Runtime
	s       *coState
	gen     uint64
	since   time.Time
	timeout []glua.LValue
	onEnd   func()
	cancel  func()
	restore []func()
	after   []func()
	ended   bool
	woken   bool
	vals    []glua.LValue
}

// NoTimeout is SuspendSpec.Timeout for a suspension only Resume (or cancellation) ends.
const NoTimeout = time.Duration(-1)

// SuspendSpec describes a suspension for Runtime.Suspend.
type SuspendSpec struct {
	// Fn names the Lua function for its error messages ("wait").
	Fn string
	// Timeout resumes the script on its own after this long (wait's delay); NoTimeout: never.
	Timeout time.Duration
	// TimeoutValues are what the suspended call returns when Timeout runs out (none: it returns
	// nothing, as Mudlet's wait does).
	TimeoutValues []glua.LValue
	// OnEnd runs once, on the loop, when the suspension ends: resumed, timed out or cancelled. A
	// user that started work for it (a request, an event subscription) drops that work here.
	OnEnd func()
}

// WaitHook lets an extension keep per-run script state across a suspension: SuspendScript runs as
// a script suspends and returns what to run just before it resumes (Mudlet restores the matches,
// line and command globals the trigger saw) and once that resumed run has stopped (Mudlet shows
// what it changed).
type WaitHook interface {
	SuspendScript() (before, after func())
}

// errNotWaiting is the error of a script that yielded its own coroutine without suspending (only
// a host function could make it: coroutine.yield refuses).
var errNotWaiting = errors.New("lua: a script yielded without suspending")

// maxTimeout bounds one suspension's timeout: Mudlet's wait takes milliseconds as an int.
const maxTimeout = 24 * time.Hour

// Suspend suspends the script running on L: the Go function calling it must return the int it
// returns (L.Yield). Where the script cannot be suspended it raises a Lua error naming spec.Fn and
// does not return. The Suspension resumes the script (Resume) when what it awaits completes.
func (r *Runtime) Suspend(L *glua.LState, spec SuspendSpec) (*Suspension, int) {
	s := r.co
	fn := spec.Fn
	if fn == "" {
		fn = "wait"
	}
	switch {
	case s == nil || !r.running:
		L.RaiseError("%s() can't be used here: no script is running", fn)
	case L != s.th && L.Parent != nil:
		L.RaiseError("%s() can't be used here: inside a coroutine the script made (yield from it instead)", fn)
	case L != s.th:
		L.RaiseError("%s() can't be used here: in a call nested inside another script's call (an event raised by a script, a function called back from Go); only the outer script can wait", fn)
	case s.noWait:
		L.RaiseError("%s() can't be used here: %s", fn, s.why)
	case !L.CanYield():
		L.RaiseError("%s() can't be used here: inside pcall, a metamethod, an iterator, a sort comparator or another function called back from Go; wait from the script's own body", fn)
	}
	d := spec.Timeout
	if d >= 0 {
		d = min(d, maxTimeout)
	}
	lim := r.opts.Script
	if most := time.Duration(lim.MaxWaitTime); most > 0 && s.waited+max(d, 0) > most {
		L.RaiseError("%s: this script would wait %v in all, over script_max_wait_time (%v)", fn, s.waited+max(d, 0), most)
	}
	if n := len(r.waits); lim.MaxWaits > 0 && n >= lim.MaxWaits {
		L.RaiseError("%s: %d scripts are already waiting in this world (script_max_waits)", fn, n)
	}
	if lim.MaxWaitsPackage > 0 {
		n := 0
		for w := range r.waits {
			if w.s.owner == s.owner {
				n++
			}
		}
		if n >= lim.MaxWaitsPackage {
			L.RaiseError("%s: %d scripts of %s are already waiting (script_max_waits_package)", fn, n, s.owner)
		}
	}
	w := &Suspension{r: r, s: s, gen: r.gen, since: r.clock.Now(), timeout: spec.TimeoutValues, onEnd: spec.OnEnd}
	r.pend = w
	r.pendDelay = d
	return w, L.Yield()
}

// Resume resumes the suspended script on a later loop turn, its suspended call returning vals. It
// does nothing once the suspension has ended (resumed, timed out or cancelled). Call it on the
// engine loop; a worker posts to the loop first.
func (w *Suspension) Resume(vals ...glua.LValue) {
	if w.ended || w.woken {
		return
	}
	w.woken = true
	w.vals = vals
	if w.cancel != nil {
		w.cancel()
	}
	w.cancel = w.r.host.Schedule(0, func() { w.r.resume(w) })
}

// Ended reports whether the suspension is over (the script resumed, or it was cancelled).
func (w *Suspension) Ended() bool { return w.ended }

// end finishes w once: it leaves the suspended set and its OnEnd runs.
func (w *Suspension) end() {
	if !w.ended {
		w.s.waited += max(w.r.clock.Now().Sub(w.since), 0)
	}
	if w.ended {
		return
	}
	w.ended = true
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	delete(w.r.waits, w)
	w.s.w = nil
	if w.onEnd != nil {
		defer func() { _ = recover() }()
		w.onEnd()
	}
}

// suspend registers the wait a script just yielded for. Runs at the end of run.
func (r *Runtime) suspend(s *coState) {
	w, d := r.pend, r.pendDelay
	r.pend = nil
	w.s = s
	s.w = w
	for _, e := range r.exts {
		if h, ok := e.(WaitHook); ok {
			before, after := h.SuspendScript()
			if before != nil {
				w.restore = append(w.restore, before)
			}
			if after != nil {
				w.after = append(w.after, after)
			}
		}
	}
	if r.waits == nil {
		r.waits = map[*Suspension]struct{}{}
	}
	r.waits[w] = struct{}{}
	if w.woken || d < 0 {
		return // resumed before it was registered (Resume scheduled the turn), or no timeout
	}
	w.cancel = r.host.Schedule(d, func() {
		w.vals = w.timeout
		r.resume(w)
	})
}

// resume runs a waiting script on from where it stopped. It runs on the engine loop, from a
// timer: a script whose world closed or reloaded, whose owner went or whose item was deleted is
// dropped instead.
func (r *Runtime) resume(w *Suspension) {
	if w.ended {
		return
	}
	w.cancel = nil
	s := w.s
	if r.closed || r.gen != w.gen || (s.alive != nil && !s.alive()) {
		w.end()
		return
	}
	if r.running {
		// a loop timer never fires inside a call, but a host that pumps its clock from inside one
		// (Mudlet's test mode) may: resume once that call is over
		w.cancel = r.host.Schedule(time.Millisecond, func() { r.resume(w) })
		return
	}
	vals, after := w.vals, w.after
	runHooks(w.restore)
	w.end()
	_, _ = r.run(s, nil, vals, 0)
	runHooks(after)
}

func runHooks(fs []func()) {
	for _, f := range fs {
		func() {
			defer func() { _ = recover() }()
			f()
		}()
	}
}

// dropWaits ends every wait for which drop is true; the scripts are never resumed.
func (r *Runtime) dropWaits(drop func(*coState) bool) {
	for w := range r.waits {
		if drop(w.s) {
			w.end()
		}
	}
}

// Waiting is how many scripts are waiting in this runtime (owner "": all of them).
func (r *Runtime) Waiting(owner string) int {
	n := 0
	for w := range r.waits {
		if owner == "" || w.s.owner == owner {
			n++
		}
	}
	return n
}

// thread takes a coroutine from the pool, or makes one.
func (r *Runtime) thread() *glua.LState {
	if n := len(r.pool); n > 0 {
		th := r.pool[n-1]
		r.pool = r.pool[:n-1]
		return th
	}
	th, _ := r.L.NewThread()
	return th
}

// maxPool is how many finished coroutines a runtime keeps for reuse.
const maxPool = 8

func (r *Runtime) release(th *glua.LState) {
	if len(r.pool) < maxPool && th.ResetThread() {
		r.pool = append(r.pool, th)
	}
}

// run starts fn on s's coroutine (fn nil: resumes it with args) under a fresh budget and the
// watchdog, and handles how it stops: finished, failed, or waiting.
func (r *Runtime) run(s *coState, fn *glua.LFunction, args []glua.LValue, nret int) (ret glua.LValue, err error) {
	ret = glua.LNil
	defer r.enterContext().Exit()
	o := r.opts
	o.MaxHeapGrowth = r.PackageMemory(s.owner) // a package's own cap (SetPackageMemory)
	b := newBudget(o)
	if r.opts.Watchdog != nil {
		var hold atomic.Pointer[core.Call]
		wc := r.opts.Watchdog.BeginIn(debugContext(s.world), "lua:"+s.owner, s.lim, func() {
			// only Stop can come before Begin has returned: a hard limit is much later
			if c := hold.Load(); c == nil || c.Stopped() {
				b.trip(ErrStopped)
			} else {
				b.trip(ErrTimeout)
			}
		}, nil)
		wc.SetStep(callStep(fn))
		hold.Store(wc)
		defer wc.End()
	}
	if a := r.dbg; a != nil {
		a.ensureHook()
		if a.trace.On(debug.TraceEngine) {
			defer a.engineCall(s)()
		}
	}
	prev, prevRunning, prevCo, prevL := r.cur, r.running, r.co, r.curL
	r.cur = callCtx{world: s.world, live: s.live, owner: s.owner}
	r.running = true
	r.co = s
	r.curL = s.th
	r.pend = nil
	L, th := r.L, s.th
	L.SetContext(b) // calls nested in this one run on L under the same budget
	th.SetContext(b)
	top := L.GetTop()
	st := glua.ResumeError
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("lua: panic: %v", rec)
			ret = glua.LNil
			st = glua.ResumeError
		}
		if te := b.tripped(); te != nil {
			err = fmt.Errorf("%s: %w", s.owner, te)
			ret = glua.LNil
			st = glua.ResumeError
		}
		L.RemoveContext()
		th.RemoveContext()
		b.stop()
		if L.GetTop() > top {
			L.SetTop(top)
		}
		r.cur, r.running, r.co, r.curL = prev, prevRunning, prevCo, prevL
		switch {
		case st == glua.ResumeYield && r.pend != nil && err == nil:
			r.suspend(s)
		case st == glua.ResumeYield:
			r.pend = nil
			err = fmt.Errorf("%s: %w", s.owner, errNotWaiting)
		default:
			if r.pend != nil { // `return wait(n)` ending the script: nothing is left to resume
				w := r.pend
				r.pend = nil
				w.ended = true
				if w.onEnd != nil {
					func() {
						defer func() { _ = recover() }()
						w.onEnd()
					}()
				}
			}
			if st == glua.ResumeOK && err == nil {
				r.release(th)
			}
		}
		if err != nil {
			if !s.quiet {
				r.logf(LogError, s.owner, "%v", err)
			}
			r.reportScriptError(s, fn, err) // gnext.go: an installed package's error goes to the server
		}
	}()
	var rets []glua.LValue
	st, err, rets = L.Resume(th, fn, args...)
	if err != nil {
		return glua.LNil, err
	}
	if st == glua.ResumeOK && nret > 0 && len(rets) > 0 {
		ret = rets[0]
	}
	return ret, nil
}

// State is the Lua state of the running call: the coroutine a script runs on, or the main state
// for a call nested in it and outside any call. A Go function raises its errors on it so they
// carry the script's position.
func (r *Runtime) State() *glua.LState {
	if r.curL != nil {
		return r.curL
	}
	return r.L
}

// callStep names a call for the timings (core.CallStat): the function's file and line, never a path.
func callStep(fn *glua.LFunction) string {
	if fn == nil {
		return "(resumed after a wait)"
	}
	if fn.Proto == nil {
		return "(host function)"
	}
	src := strings.TrimLeft(fn.Proto.SourceName, "@=")
	if i := strings.LastIndexAny(src, `/\`); i >= 0 {
		src = src[i+1:]
	}
	if len(src) > 60 {
		src = src[:60]
	}
	if fn.Proto.LineDefined == 0 {
		return "(load) " + src
	}
	return fmt.Sprintf("%s:%d", src, fn.Proto.LineDefined)
}

// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
)

// Script control new in Mudlet 5.x: waitForEvent, pumpEvents and rearmLazyGlobals. Mudlet offers
// all three only in its test mode (MUDLET_TEST_MODE), for its own specs. Here test mode is
// Options.TestMode, and pumping is Options.Pump (the spec harness advances its clock and runs what
// is due). On the engine loop a script cannot block, so there is no pumping outside tests:
// pumpEvents and rearmLazyGlobals answer nil and Mudlet's message there, while waitForEvent
// suspends the script's coroutine (lua.Runtime.Suspend) until the event is raised or the timeout
// runs out, the loop running on meanwhile (an extension: Mudlet refuses it outside test mode).

// eventWait is one waitForEvent in progress: the first raise of the event captures its arguments.
type eventWait struct {
	name     string
	captured bool
	args     []glua.LValue
	wake     *lua.Suspension // outside test mode: the suspended script, resumed with the args
}

func (m *Layer) dropWait(w *eventWait) {
	for i, x := range m.waits {
		if x == w {
			m.waits = append(m.waits[:i], m.waits[i+1:]...)
			return
		}
	}
}

// SuspendScript implements lua.WaitHook: a script that waits gets back the matches, multimatches,
// line and command globals and the cursor it had (the line found again if it is still in the
// buffer), and what its resumed run changes is shown.
func (m *Layer) SuspendScript() (before, after func()) {
	s := m.saveDispatch()
	return func() {
			m.restoreDispatch(s, true)
			m.env.RawSetString("command", s.command)
		}, func() {
			if m.ok() {
				m.emit()
			}
		}
}

// alive is a suspended script's check before it resumes: not after the world's Mudlet scripts
// were turned off for breaching their limits.
func (m *Layer) alive() bool { return !m.lim.off }

// call runs fn as Runtime.Call does, suspended runs checked with alive.
func (m *Layer) call(kind lua.CallKind, owner, world string, fn *glua.LFunction, args ...glua.LValue) (glua.LValue, error) {
	return m.r.CallWith(lua.CallOpts{Kind: kind, Owner: owner, World: world, Alive: m.alive}, fn, args...)
}

// noteEvent hands a raised event to the waits pending on it (called by raiseEvent).
func (m *Layer) noteEvent(args []glua.LValue) {
	if len(m.waits) == 0 {
		return
	}
	name := args[0].String()
	for _, w := range m.waits {
		if !w.captured && w.name == name {
			w.captured = true
			w.args = append([]glua.LValue(nil), args...) // the name first, as Mudlet returns it
			if w.wake != nil {
				w.wake.Resume(w.args...)
			}
		}
	}
}

// pump advances the host by d (test mode only), in steps, stopping early when done says so.
func (m *Layer) pump(d time.Duration, done func() bool) {
	const step = 10 * time.Millisecond
	for left := d; ; left -= step {
		if done != nil && done() {
			return
		}
		if left <= 0 {
			return
		}
		m.opts.Pump(min(step, left))
		m.flushOutput()
	}
}

func (m *Layer) installTestMode() {
	testOnly := func(L *glua.LState, fn string) bool {
		if m.opts.TestMode && m.opts.Pump != nil {
			return true
		}
		L.Push(glua.LNil)
		L.Push(glua.LString(fn + ": only available in test mode (set the MUDLET_TEST_MODE environment variable)"))
		return false
	}
	clampMs := func(L *glua.LState, fn string, n int, what string, def int) time.Duration {
		ms := def
		if L.Get(n) != glua.LNil {
			ms = intArg(L, fn, n, what)
		}
		return time.Duration(min(max(ms, 0), 30000)) * time.Millisecond
	}
	m.fn("waitForEvent", func(L *glua.LState) int {
		name := checkString(L, "waitForEvent", 1, "event name")
		if name == "" {
			return warn(L, false, "event name cannot be empty")
		}
		d := clampMs(L, "waitForEvent", 2, "timeout in milliseconds", 3000)
		timedOut := []glua.LValue{glua.LNil, glua.LString("waitForEvent: timed out after " + strconv.Itoa(int(d/time.Millisecond)) + "ms waiting for event '" + name + "'")}
		if !m.opts.TestMode || m.opts.Pump == nil {
			w := &eventWait{name: name}
			s, n := m.r.Suspend(L, lua.SuspendSpec{Fn: "waitForEvent", Timeout: d, TimeoutValues: timedOut,
				OnEnd: func() { m.dropWait(w) }})
			w.wake = s
			m.waits = append(m.waits, w)
			return n
		}
		w := &eventWait{name: name}
		m.waits = append(m.waits, w)
		m.pump(d, func() bool { return w.captured })
		m.dropWait(w)
		if !w.captured {
			L.Push(timedOut[0])
			L.Push(timedOut[1])
			return 2
		}
		for _, a := range w.args {
			L.Push(a)
		}
		return len(w.args)
	})
	m.fn("pumpEvents", func(L *glua.LState) int {
		if !testOnly(L, "pumpEvents") {
			return 2
		}
		m.pump(clampMs(L, "pumpEvents", 1, "duration in milliseconds", 50), nil)
		return pushTrue(L)
	})
	// rearmLazyGlobals re-installs Mudlet's lazily built matches/line globals; this layer sets
	// them eagerly, so there is nothing to rearm (Mudlet's answer when they are not installed).
	m.fn("rearmLazyGlobals", func(L *glua.LState) int {
		if !testOnly(L, "rearmLazyGlobals") {
			return 2
		}
		L.Push(glua.LFalse)
		return 1
	})
}

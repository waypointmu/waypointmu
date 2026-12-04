// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"fmt"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// Extension is a layer built on a Runtime: the Mudlet compatibility layer (lang/lua/mudlet) is one.
// It adds globals to the Lua state and its own stage for lines, typed input and events, after the
// runtime's own wpmu.* rules. Every method runs on the engine loop.
type Extension interface {
	// Install runs when the extension is added and again after every Reload has rebuilt the Lua
	// state, before the runtime's scripts run again.
	Install(r *Runtime) error
	// Line sees each game line or prompt after the runtime's own rules; it may restyle or gag it.
	Line(world string, ln *LineEdit)
	// Input is offered a typed line after the runtime's own aliases did not take it; true
	// consumes it.
	Input(world, text string) bool
	// Event sees every event delivered with FireEvent/FireEventFor (connect, disconnect, gmcp),
	// before the runtime's own handlers.
	Event(world, name string, payload any)
	// Close runs when the runtime closes and before Reload rebuilds the state.
	Close()
}

// ScriptEnver is implemented by an extension that runs the world's scripts in its own environment
// (Mudlet's one shared global table): LoadString, LoadFile and Exec then use that environment
// instead of a private one per script.
type ScriptEnver interface {
	ScriptEnv() *glua.LTable
}

// OwnerUnloader is implemented by an extension that keeps things per owner (Mudlet's windows):
// Unload tells it the script is gone, so it removes what that script made.
type OwnerUnloader interface {
	UnloadOwner(owner string)
}

// LineEdit is one line handed to an Extension.
type LineEdit struct {
	Spans    []proto.Span
	Prompt   bool
	Gagged   bool // an earlier stage (TF) or a wpmu.* rule gagged it
	Gag      bool // the extension gags it
	Modified bool // the extension changed Spans
	// After are lines the extension wrote while it handled this one (Mudlet's echo with a
	// newline in a trigger); they are shown after it.
	After [][]proto.Span
}

// Use adds ext to the runtime and installs it. It stays installed across Reload.
func (r *Runtime) Use(ext Extension) error {
	if r.closed {
		return ErrClosed
	}
	r.exts = append(r.exts, ext)
	return ext.Install(r)
}

// Extensions lists the installed extensions.
func (r *Runtime) Extensions() []Extension { return append([]Extension(nil), r.exts...) }

func (r *Runtime) scriptEnv() *glua.LTable {
	for _, e := range r.exts {
		if se, ok := e.(ScriptEnver); ok {
			if env := se.ScriptEnv(); env != nil {
				return env
			}
		}
	}
	return nil
}

// Host returns the runtime's host.
func (r *Runtime) Host() Host { return r.host }

// Now is the runtime's clock.
func (r *Runtime) Now() float64 { return r.nowSeconds() }

// Clock returns the runtime's time source.
func (r *Runtime) Clock() Clock { return r.clock }

// CurrentWorld is the world the running call acts for ("" outside a call or when none).
func (r *Runtime) CurrentWorld() string { return r.cur.world }

// CurrentOwner is the script or package the running call belongs to ("" outside a call): the
// name it was loaded under, or the owner a handler was registered with. Extensions record it on
// what a call creates, so unloading the owner can remove it.
func (r *Runtime) CurrentOwner() string { return r.cur.owner }

// Live reports whether the running call may have side effects (false while replaying backlog).
func (r *Runtime) Live() bool { return r.cur.live }

// Running reports whether a Lua call is in progress.
func (r *Runtime) Running() bool { return r.running }

// CallDepth is how deep the running call is: 0 outside any call, 1 in a call from the engine, one
// more for each call nested inside it (a script calling back into Lua through the host). An
// extension uses it to tell which call a Go function was called from.
func (r *Runtime) CallDepth() int {
	if !r.running {
		return 0
	}
	return 1 + r.nested
}

// Logf reports a message through Host.Log.
func (r *Runtime) Logf(level LogLevel, owner, format string, a ...any) {
	r.logf(level, owner, format, a...)
}

// MinTimerInterval is the smallest delay wpmu.* timers accept.
func (r *Runtime) MinTimerInterval() float64 { return r.opts.MinTimerInterval.Seconds() }

// NewEnv builds a sandboxed environment like a script's own: the safe base library, private
// copies of string, table, math, os and coroutine, env-bound load/loadstring, require, print and
// the wpmu API.
func (r *Runtime) NewEnv(name string) *glua.LTable { return r.newEnv(name, "").env }

// RawGlobals returns the state's real global table (stripped of everything unsafe by the
// sandbox). Extensions use it only to recognise it, e.g. to never hand it to a script.
func (r *Runtime) RawGlobals() *glua.LTable { return r.L.Get(glua.GlobalsIndex).(*glua.LTable) }

// CallKind picks the wall-clock limits of a call.
type CallKind int

// Kinds of call (Options.Limits).
const (
	CallHandler CallKind = iota // triggers, events, timers
	CallAlias                   // aliases and the console
	CallLoad                    // a script or library chunk
)

func (r *Runtime) limits(k CallKind) core.CallLimits {
	switch k {
	case CallAlias:
		return r.opts.Limits.Alias
	case CallLoad:
		return r.opts.Limits.Load
	}
	return r.opts.Limits.Handler
}

// Call runs fn under the runtime's budget for kind, as owner acting for world, and returns its
// first result. A call made while another is running is nested in it (shares its budget). Errors
// are logged through Host.Log and returned.
func (r *Runtime) Call(kind CallKind, owner, world string, fn *glua.LFunction, args ...glua.LValue) (glua.LValue, error) {
	return r.call(r.limits(kind), owner, world, true, fn, 1, args...)
}

// CallOpts are the options of CallWith.
type CallOpts struct {
	Kind  CallKind
	Owner string
	World string
	// Alive, if set, is asked before a suspended run resumes (coro.go): false drops it, as when
	// the trigger, timer or key whose script it is was deleted.
	Alive func() bool
	// NoSuspend, if set, is why the call must answer at once (a Lua trigger condition): wait and
	// the other suspending calls raise an error naming it.
	NoSuspend string
}

// CallWith is Call with options. A run that suspends (wait) returns nil at once; the rest of it
// runs when it is resumed.
func (r *Runtime) CallWith(o CallOpts, fn *glua.LFunction, args ...glua.LValue) (glua.LValue, error) {
	s := &coState{owner: o.Owner, world: o.World, live: true, lim: r.limits(o.Kind), alive: o.Alive,
		noWait: o.NoSuspend != "", why: o.NoSuspend}
	return r.start(s, fn, 1, args...)
}

// Run compiles src as chunk and runs it in env under the load limits.
func (r *Runtime) Run(env *glua.LTable, owner, chunk, src string) error {
	if r.closed {
		return ErrClosed
	}
	if strings.HasPrefix(src, "\x1b") {
		err := fmt.Errorf("%s: %w", owner, errBinaryChunk)
		r.logf(LogError, owner, "%v", err)
		return err
	}
	fn, err := Load(r.L, strings.NewReader(src), chunk)
	if err != nil {
		err = fmt.Errorf("%s: %w", owner, err)
		r.logf(LogError, owner, "%v", err)
		return err
	}
	fn.Env = env
	_, err = r.call(r.opts.Limits.Load, owner, r.cur.world, true, fn, 0)
	return err
}

// installExts re-installs every extension on a fresh state (Reload).
func (r *Runtime) installExts() error {
	var first error
	for _, e := range r.exts {
		if err := e.Install(r); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (r *Runtime) closeExts() {
	for _, e := range r.exts {
		e.Close()
	}
}

// extLine runs the extensions' line stage over st.
func (r *Runtime) extLine(world string, prompt bool, st *lineState) {
	for _, e := range r.exts {
		le := &LineEdit{Spans: st.spans, Prompt: prompt, Gagged: st.earlier || st.gag}
		e.Line(world, le)
		if le.Gag {
			st.gag = true
		}
		if le.Modified {
			st.setSpans(le.Spans)
		}
		st.after = append(st.after, le.After...)
	}
}

func (r *Runtime) extInput(world, text string) bool {
	for _, e := range r.exts {
		if e.Input(world, text) {
			return true
		}
	}
	return false
}

func (r *Runtime) extEvent(world, name string, payload any) {
	for _, e := range r.exts {
		e.Event(world, name, payload)
	}
}

// SpanCursor is a trigger.Cursor that also carries the line's styled spans: Matcher then hands
// the spans to the Lua stage and writes restyled spans back, so colour changes (Mudlet's
// setFgColor) reach the display. A plain Cursor sees only text replacements.
type SpanCursor interface {
	Spans() []proto.Span
	SetSpans([]proto.Span)
}

// LineAppender is a trigger.Cursor that can show lines after the current one (LineResult.After).
// Without it Matcher shows them through Host.Echo, which may put them before the line.
type LineAppender interface {
	AppendLine([]proto.Span)
}

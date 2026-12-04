// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"

	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

// The Lua debugger (docs/design/24-execution-contexts.md, sections 3 and 4.1). A DebugAgent
// installs our gopher-lua fork's hook on a runtime while it has breakpoints, a step, a pause
// request or a trace, and takes it out after. Until phase P3 a pause suspends the script run
// exactly as wait() does (the hook yields its coroutine at the instruction boundary), so it is
// possible only where wait() would be: in the run's own coroutine body, not under pcall, a
// metamethod, an iterator, a comparator, a nested call or a trigger condition. A breakpoint hit
// anywhere else is reported as a logpoint with wouldPause. Other scripts of the world keep running
// while one is paused. Everything runs on the engine loop.

// Runtime is the runtime the agent debugs.
func (a *DebugAgent) Runtime() *Runtime { return a.r }

// Closed reports whether the runtime was closed.
func (r *Runtime) Closed() bool { return r.closed }

// debugContext is the execution context of a world's scripts ("" is the global state, the user's).
func debugContext(world string) string { return debug.ContextID(world) }

// keepSources turns on with the first debugger agent in the process: from then on chunks keep
// their text for Sources. A process with no debugger keeps none (memory, and the heap-growth
// heuristic of calls, stay as before); a client that wants every source makes its debugger
// server and agents at startup, before scripts load.
var keepSources atomic.Bool

// sources keeps every chunk's text by state and chunk name, for the debugger's Sources.
var sources = &sourceReg{m: map[*glua.Global]map[string]string{}}

type sourceReg struct {
	mu sync.Mutex
	m  map[*glua.Global]map[string]string
}

func (s *sourceReg) put(L *glua.LState, name string, src []byte) {
	if L == nil || L.G == nil || name == "=wpmu" || name == "=debugger" || !keepSources.Load() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.m[L.G]
	if m == nil {
		m = map[string]string{}
		s.m[L.G] = m
	}
	m[name] = string(src)
}

func (s *sourceReg) drop(L *glua.LState) {
	s.mu.Lock()
	delete(s.m, L.G)
	s.mu.Unlock()
}

func (s *sourceReg) list(L *glua.LState) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for k, v := range s.m[L.G] {
		out[k] = v
	}
	return out
}

// ScriptID is the debugger's id for a chunk name ("@pkg/init.lua" -> "lua:pkg/init.lua").
func ScriptID(chunk string) string { return "lua:" + strings.TrimLeft(chunk, "@=") }

// DebugAgent is one Lua runtime's debugger.
type DebugAgent struct {
	r   *Runtime
	srv *debug.Server
	ctx string
	now func() time.Time

	bps    []debug.Breakpoint
	byLine map[int][]int // line -> indexes into bps (location breakpoints)
	funcs  []int         // function breakpoints
	hits   debug.Hits
	trace  debug.TraceSpec
	calls  []time.Time

	pauseReq  bool
	step      debug.StepMode
	stepCo    *coState
	stepDepth int

	paused *pausedRun
	hookL  *glua.LState // the state the hook runs on, while it runs
	busy   bool         // the agent itself is evaluating: no events
}

type pausedRun struct {
	w      *Suspension
	th     *glua.LState
	frames []glua.DebugFrame
}

// NewDebugAgent attaches a debugger agent for context ctx (debug.ContextID(world)) to r and
// registers it with srv. Close detaches it.
func NewDebugAgent(r *Runtime, ctx string, srv *debug.Server) *DebugAgent {
	a := &DebugAgent{r: r, srv: srv, ctx: ctx, now: time.Now, hits: debug.Hits{}}
	r.dbg = a
	keepSources.Store(true)
	srv.Register(a)
	return a
}

// Close takes the hook out, ends a pause and unregisters.
func (a *DebugAgent) Close() {
	a.bps, a.byLine, a.funcs, a.trace, a.pauseReq, a.step = nil, nil, nil, debug.TraceSpec{}, false, debug.Continue
	if a.paused != nil {
		a.Resume(debug.Continue)
	}
	a.ensureHook()
	if a.r.dbg == a {
		a.r.dbg = nil
	}
	a.srv.Unregister(a)
}

const whyNoPause = "a Lua script pauses only where it could wait() until phase P3: not under pcall, a metamethod, an iterator, a comparator, a nested call or a trigger condition"

func (a *DebugAgent) Context() string { return a.ctx }
func (a *DebugAgent) Lang() string    { return "lua" }

func (a *DebugAgent) Scripts() []debug.Script {
	if a.r.L == nil {
		return nil
	}
	var out []debug.Script
	for name, src := range sources.list(a.r.L) {
		id := ScriptID(name)
		out = append(out, debug.Script{ID: id, Ctx: a.ctx, Lang: "lua", Name: strings.TrimLeft(name, "@="),
			Path: strings.TrimLeft(name, "@="), Lines: strings.Count(src, "\n") + 1})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (a *DebugAgent) Source(id string) (debug.Source, error) {
	if a.r.L != nil {
		for name, src := range sources.list(a.r.L) {
			if ScriptID(name) == id {
				return debug.Source{Script: id, Text: src}, nil
			}
		}
	}
	return debug.Source{}, debug.Errorf(debug.ErrNotFound, "no Lua script %s in %s", id, a.ctx)
}

func (a *DebugAgent) SetBreakpoints(bps []debug.Breakpoint) {
	a.bps = bps
	a.byLine = map[int][]int{}
	a.funcs = nil
	for i, b := range bps {
		switch {
		case b.Location != nil && b.Location.Line > 0:
			a.byLine[b.Location.Line] = append(a.byLine[b.Location.Line], i)
		case b.Function != nil:
			a.funcs = append(a.funcs, i)
		}
	}
	a.ensureHook()
}

func (a *DebugAgent) SetTrace(t debug.TraceSpec) {
	a.trace = t
	a.calls = a.calls[:0]
	a.ensureHook()
}

func (a *DebugAgent) wantHook() bool {
	return len(a.bps) > 0 || a.pauseReq || a.step != debug.Continue || a.trace.On(debug.TraceLuaCall)
}

// ensureHook installs or removes the hook to match what the agent needs (also after Reload,
// which makes a new state).
func (a *DebugAgent) ensureHook() {
	L := a.r.L
	if L == nil || a.r.closed {
		return
	}
	fn, _ := L.Hook()
	switch want := a.wantHook(); {
	case want && fn == nil:
		L.SetHook(a.hook, glua.MaskCall|glua.MaskReturn|glua.MaskLine)
	case !want && fn != nil:
		L.SetHook(nil, 0)
	}
}

// Pause pauses the next line that can pause.
func (a *DebugAgent) Pause() error {
	a.pauseReq = true
	a.ensureHook()
	return nil
}

func (a *DebugAgent) Resume(mode debug.StepMode) error {
	p := a.paused
	if p == nil {
		return debug.Errorf(debug.ErrNotPaused, "%s is not paused", a.ctx)
	}
	a.step = mode
	if mode != debug.Continue {
		a.stepCo, a.stepDepth = p.w.s, luaDepth(p.frames)
	} else {
		a.stepCo = nil
	}
	a.paused = nil
	a.ensureHook()
	p.w.Resume()
	a.srv.NotifyResumed(a)
	return nil
}

func (a *DebugAgent) Abort() bool {
	p := a.paused
	if p == nil {
		return false
	}
	a.paused = nil
	a.step, a.stepCo = debug.Continue, nil
	p.w.end()
	a.r.logf(LogError, p.w.s.owner, "%v", ErrStopped)
	a.srv.NotifyResumed(a)
	a.ensureHook()
	return true
}

func (a *DebugAgent) Stack() ([]debug.Frame, error) {
	if a.paused == nil {
		return nil, debug.Errorf(debug.ErrNotPaused, "%s is not paused", a.ctx)
	}
	return toFrames(a.paused.frames), nil
}

func toFrames(fs []glua.DebugFrame) []debug.Frame {
	var out []debug.Frame
	for _, f := range fs {
		if f.Go {
			continue
		}
		name := f.Name
		if name == "" && f.LineDefined == 0 {
			name = "main chunk"
		}
		out = append(out, debug.Frame{Index: len(out), Lang: "lua", Name: name, Script: ScriptID(f.Source), Line: f.Line})
	}
	return out
}

// luaFrames are the Lua frames (Go frames left out), as toFrames numbers them.
func luaFrames(fs []glua.DebugFrame) []glua.DebugFrame {
	var out []glua.DebugFrame
	for _, f := range fs {
		if !f.Go {
			out = append(out, f)
		}
	}
	return out
}

func luaDepth(fs []glua.DebugFrame) int { return len(luaFrames(fs)) }

func (a *DebugAgent) Scopes(frame int) ([]debug.Scope, error) {
	if a.paused == nil {
		return nil, debug.Errorf(debug.ErrNotPaused, "%s is not paused", a.ctx)
	}
	return a.scopesOf(a.paused.th, a.paused.frames, frame)
}

func (a *DebugAgent) scopesOf(th *glua.LState, all []glua.DebugFrame, frame int) ([]debug.Scope, error) {
	fs := luaFrames(all)
	if frame < 0 || frame >= len(fs) {
		return nil, debug.Errorf(debug.ErrNotFound, "no frame %d", frame)
	}
	locals, ups, _ := frameVars(th, fs[frame].Level)
	return []debug.Scope{{Kind: "local", Value: varsValue(locals)}, {Kind: "upvalues", Value: varsValue(ups)}}, nil
}

type luaVar struct {
	name string
	v    glua.LValue
}

// frameVars reads a frame's active locals and its function's upvalues, and the function.
func frameVars(th *glua.LState, level int) (locals, ups []luaVar, fn *glua.LFunction) {
	dbg, ok := th.GetStack(level)
	if !ok {
		return nil, nil, nil
	}
	for i := 1; ; i++ {
		name, v := th.GetLocal(dbg, i)
		if name == "" {
			break
		}
		if !strings.HasPrefix(name, "(") {
			locals = append(locals, luaVar{name, v})
		}
	}
	if f, err := th.GetInfo("f", dbg, glua.LNil); err == nil {
		fn, _ = f.(*glua.LFunction)
	}
	if fn != nil && !fn.IsG {
		for i := 1; ; i++ {
			name, v := th.GetUpvalue(fn, i)
			if name == "" {
				break
			}
			ups = append(ups, luaVar{name, v})
		}
	}
	return locals, ups, fn
}

func varsValue(vs []luaVar) devtools.Value {
	out := devtools.Value{Type: "object", Text: strconv.Itoa(len(vs)) + " variables"}
	for _, v := range vs {
		out.Children = append(out.Children, devtools.Field{Key: v.name, Value: LuaValue(v.v)})
	}
	return out
}

// frameEnv is a table that shows a frame's upvalues and locals and falls back to its function's
// environment: what an expression evaluated "in the frame" sees. Assigning to it does not change
// the frame's variables.
func frameEnv(L, th *glua.LState, level int) *glua.LTable {
	locals, ups, fn := frameVars(th, level)
	t := L.NewTable()
	for _, v := range ups {
		t.RawSetString(v.name, v.v)
	}
	for _, v := range locals {
		t.RawSetString(v.name, v.v)
	}
	if fn != nil && fn.Env != nil {
		mt := L.NewTable()
		mt.RawSetString("__index", fn.Env)
		L.SetMetatable(t, mt)
	}
	return t
}

func (a *DebugAgent) Eval(frame int, expr string) devtools.Result {
	if L := a.hookL; L != nil { // inside the hook (the watches of a pause being made)
		fs := luaFrames(L.DebugFrames())
		if frame < 0 || frame >= len(fs) {
			return devtools.Result{Lang: "lua", Code: expr, Error: &devtools.ScriptError{Message: "no such frame"}}
		}
		v, err := a.evalHere(L, fs[frame].Level, expr)
		if err != nil {
			return devtools.Result{Lang: "lua", Code: expr, Error: &devtools.ScriptError{Message: luaErrText(err)}}
		}
		return devtools.Result{Lang: "lua", Code: expr, Values: []devtools.Value{LuaValue(v)}}
	}
	if a.paused == nil {
		return devtools.Result{Lang: "lua", Code: expr, Error: &devtools.ScriptError{Message: a.ctx + " is not paused"}}
	}
	fs := luaFrames(a.paused.frames)
	if frame < 0 || frame >= len(fs) {
		return devtools.Result{Lang: "lua", Code: expr, Error: &devtools.ScriptError{Message: "no such frame"}}
	}
	env := frameEnv(a.r.L, a.paused.th, fs[frame].Level)
	a.busy = true
	defer func() { a.busy = false }()
	_, world := debug.ParseContextID(a.ctx)
	res := a.r.inspectEnv(world, expr, env, "=debugger")
	res.Lang, res.Code = "lua", expr
	return res
}

// evalHere evaluates expr in a frame of L from inside the hook.
func (a *DebugAgent) evalHere(L *glua.LState, level int, expr string) (glua.LValue, error) {
	fn, err := Load(L, strings.NewReader("return "+expr), "=debugger")
	if err != nil {
		if fn, err = Load(L, strings.NewReader(expr), "=debugger"); err != nil {
			return glua.LNil, err
		}
	}
	fn.Env = frameEnv(L, L, level)
	a.busy = true
	defer func() { a.busy = false }()
	if err := L.CallByParam(glua.P{Fn: fn, NRet: 1, Protect: true}); err != nil {
		return glua.LNil, err
	}
	v := L.Get(-1)
	L.Pop(1)
	return v, nil
}

// engineCall traces a call the engine makes into Lua (a trigger, alias, timer, event handler).
func (a *DebugAgent) engineCall(s *coState) func() {
	if !a.trace.Match(s.owner) {
		return func() {}
	}
	start := a.now()
	a.srv.NotifyTrace(debug.TraceEvent{Ctx: a.ctx, Kind: debug.TraceEngine, Phase: debug.PhaseCall, Name: "lua:" + s.owner})
	return func() {
		a.srv.NotifyTrace(debug.TraceEvent{Ctx: a.ctx, Kind: debug.TraceEngine, Phase: debug.PhaseReturn,
			Name: "lua:" + s.owner, Dur: a.now().Sub(start).Microseconds()})
	}
}

func (a *DebugAgent) hook(L *glua.LState, ev glua.HookEvent, line int) glua.HookAction {
	if a.busy {
		return glua.HookContinue
	}
	a.hookL = L
	defer func() { a.hookL = nil }()
	switch ev {
	case glua.HookCall:
		var top glua.DebugFrame
		if fs := L.DebugFrames(); len(fs) > 0 {
			top = fs[0]
		}
		if a.trace.On(debug.TraceLuaCall) {
			a.calls = append(a.calls, a.now())
			if name := frameName(top); a.trace.Match(name) {
				a.srv.NotifyTrace(debug.TraceEvent{Ctx: a.ctx, Kind: debug.TraceLuaCall, Phase: debug.PhaseCall, Name: name,
					Depth: len(a.calls), Where: strings.TrimLeft(top.Source, "@=") + ":" + strconv.Itoa(top.LineDefined)})
			}
		}
		for _, i := range a.funcs {
			if bp := &a.bps[i]; bp.Function.Lang == "lua" && bp.Function.Name == top.Name && top.Name != "" {
				if act := a.hit(L, bp); act == glua.HookYield {
					return act
				}
			}
		}
	case glua.HookReturn:
		if a.trace.On(debug.TraceLuaCall) {
			var dur time.Duration
			if n := len(a.calls); n > 0 {
				dur = a.now().Sub(a.calls[n-1])
				a.calls = a.calls[:n-1]
			}
			var top glua.DebugFrame
			if fs := L.DebugFrames(); len(fs) > 0 {
				top = fs[0]
			}
			if name := frameName(top); a.trace.Match(name) {
				a.srv.NotifyTrace(debug.TraceEvent{Ctx: a.ctx, Kind: debug.TraceLuaCall, Phase: debug.PhaseReturn, Name: name,
					Depth: len(a.calls) + 1, Dur: dur.Microseconds()})
			}
		}
	case glua.HookLine:
		if a.pauseReq {
			if act := a.pauseHere(L, debug.ReasonPause, nil, false); act == glua.HookYield {
				a.pauseReq = false
				return act
			}
		}
		if a.step != debug.Continue && a.r.co == a.stepCo && a.r.co != nil {
			d := luaDepth(L.DebugFrames())
			stop := a.step == debug.StepInto ||
				(a.step == debug.StepOver && d <= a.stepDepth) ||
				(a.step == debug.StepOut && d < a.stepDepth)
			if stop {
				if act := a.pauseHere(L, debug.ReasonStep, nil, true); act == glua.HookYield {
					return act
				}
			}
		}
		idx := a.byLine[line]
		if len(idx) == 0 {
			return glua.HookContinue
		}
		var src string
		if dbg, ok := L.GetStack(0); ok {
			if _, err := L.GetInfo("S", dbg, glua.LNil); err == nil {
				src = ScriptID(dbg.Source)
			}
		}
		for _, i := range idx {
			if bp := &a.bps[i]; bp.Location.Script == src {
				if act := a.hit(L, bp); act == glua.HookYield {
					return act
				}
			}
		}
	}
	return glua.HookContinue
}

func frameName(f glua.DebugFrame) string {
	if f.Name != "" {
		return f.Name
	}
	return "function " + strings.TrimLeft(f.Source, "@=") + ":" + strconv.Itoa(f.LineDefined)
}

func (a *DebugAgent) hit(L *glua.LState, bp *debug.Breakpoint) glua.HookAction {
	if bp.Condition != "" {
		v, err := a.evalHere(L, 0, bp.Condition)
		if err != nil || !glua.LVAsBool(v) {
			return glua.HookContinue
		}
	}
	if !a.hits.Hit(bp) {
		return glua.HookContinue
	}
	if bp.IsLogpoint() {
		text := debug.Interpolate(bp.LogMessage, func(expr string) string {
			v, err := a.evalHere(L, 0, expr)
			if err != nil {
				return "<" + luaErrText(err) + ">"
			}
			return glua.LVAsString(L.ToStringMeta(v))
		})
		a.srv.NotifyLogpoint(a, debug.LogpointParams{BP: bp.ID, Text: text, Frame: a.topFrame(L)})
		return glua.HookContinue
	}
	return a.pauseHere(L, debug.ReasonBreakpoint, []string{bp.ID}, false)
}

func (a *DebugAgent) topFrame(L *glua.LState) debug.Frame {
	if fs := toFrames(L.DebugFrames()); len(fs) > 0 {
		return fs[0]
	}
	return debug.Frame{Lang: "lua"}
}

// canPause reports whether the script on L can be suspended here, and why not.
func (a *DebugAgent) canPause(L *glua.LState) (bool, string) {
	s := a.r.co
	switch {
	case s == nil || !a.r.running:
		return false, "no script run"
	case L != s.th:
		return false, "in a nested call or a coroutine the script made"
	case s.noWait:
		return false, s.why
	case !L.CanYield():
		return false, "under pcall, a metamethod, an iterator or another call made from Go"
	case a.paused != nil:
		return false, "another script of this context is paused"
	}
	return true, ""
}

// pauseHere suspends the run at this instruction (HookYield), or reports a breakpoint that could
// not pause (quiet for steps, which go on to the next line that can).
func (a *DebugAgent) pauseHere(L *glua.LState, reason string, bpIDs []string, quiet bool) glua.HookAction {
	if ok, why := a.canPause(L); !ok {
		if !quiet {
			id := ""
			if len(bpIDs) > 0 {
				id = bpIDs[0]
			}
			sc, _ := a.scopesOf(L, L.DebugFrames(), 0)
			a.srv.NotifyLogpoint(a, debug.LogpointParams{BP: id, Frame: a.topFrame(L), WouldPause: true,
				Why: whyNoPause + " (here: " + why + ")", Scopes: sc})
		}
		return glua.HookContinue
	}
	s := a.r.co
	waited := s.waited
	w := &Suspension{r: a.r, s: s, gen: a.r.gen, since: a.r.clock.Now()}
	w.onEnd = func() {
		s.waited = waited // time paused in the debugger is not the script's waiting
		if a.paused != nil && a.paused.w == w {
			a.paused = nil
			a.srv.NotifyResumed(a)
		}
	}
	a.r.pend, a.r.pendDelay = w, NoTimeout
	frames := L.DebugFrames()
	a.paused = &pausedRun{w: w, th: L, frames: frames}
	a.step, a.stepCo = debug.Continue, nil
	a.srv.NotifyPaused(a, debug.PausedParams{Reason: reason, Frames: toFrames(frames), Breakpoints: bpIDs})
	return glua.HookYield
}

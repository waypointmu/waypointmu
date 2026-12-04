// SPDX-License-Identifier: GPL-3.0-or-later

package debug

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

// Agent is one language's debugger inside a context (lang/lua, lang/tf, lang/js implement it).
// Every method is called on the context's loop (in P1 and P2 the engine loop).
type Agent interface {
	Context() string // "world:Achaea", "tf", "ext:id", "user"
	Lang() string    // lua, js, tf
	Scripts() []Script
	Source(script string) (Source, error)
	// SetBreakpoints hands the agent its enabled breakpoints (already filtered to its context and
	// language); an empty list lets it take its hook out.
	SetBreakpoints(bps []Breakpoint)
	SetTrace(t TraceSpec)
	// Pause asks the agent to pause at the next point where it can (24 section 3.4).
	Pause() error
	Resume(mode StepMode) error
	// Abort ends a paused run without resuming it ("Stop this script" on a paused context).
	Abort() bool
	Stack() ([]Frame, error)
	Scopes(frame int) ([]Scope, error)
	Eval(frame int, expr string) devtools.Result
}

// Options configure a Server.
type Options struct {
	// Run runs f on the engine loop and waits for it (required). In P3 each context has its own
	// loop and the server routes to it; the signature stays.
	Run func(f func()) error
	// Hub is the client's DevTools hub: the Console, Network and Events streams (may be nil).
	Hub *devtools.Hub
	// Watchdog serves Debugger.stopScript (may be nil).
	Watchdog *core.Watchdog
	// Contexts is the engine's execution contexts (24 P2), whose accounting says which context
	// is running now (may be nil: the watchdog's calls in flight say it).
	Contexts *core.Contexts
	// Policy is the host's devtools_remote setting, read at each Connect (nil: off).
	Policy func() Policy
	// MaxTrace bounds one trace (default 50000 events).
	MaxTrace int
	// Now is the clock (nil: core.RealClock). Agents read time through Server.Now, so loop-owned
	// bindings never call time.Now (docs/design/02-concurrency.md, rule 1).
	Now func() time.Time
}

// Server is the debug router (24 section 3.6): the context registry, the breakpoint table, the
// trace switch and the client sessions. Its methods are safe from any goroutine; agents call
// the Agent-side methods (Register, NotifyPaused...) on their loop.
type Server struct {
	o Options

	mu       sync.Mutex
	agents   map[string][]Agent
	bps      []Breakpoint
	nextBP   int
	inactive bool
	watches  map[string][]string
	paused   map[string]*PausedParams
	trace    TraceSpec
	traceCtx string
	traced   int
	sessions map[*Session]struct{}

	deliverMu sync.Mutex
}

// NewServer makes a server.
func NewServer(o Options) *Server {
	if o.MaxTrace <= 0 {
		o.MaxTrace = 50000
	}
	if o.Now == nil {
		o.Now = core.RealClock{}.Now
	}
	return &Server{o: o, agents: map[string][]Agent{}, watches: map[string][]string{},
		paused: map[string]*PausedParams{}, sessions: map[*Session]struct{}{}}
}

// Now is the server's clock (Options.Now): the time source of every agent. Safe from any goroutine.
func (s *Server) Now() time.Time { return s.o.Now() }

// Hub is the server's DevTools hub (nil when none).
func (s *Server) Hub() *devtools.Hub { return s.o.Hub }

// ---- the agents' side (on their loop) ----

// Register adds an agent and hands it the breakpoints and trace that concern it.
func (s *Server) Register(a Agent) {
	ctx := a.Context()
	s.mu.Lock()
	first := len(s.agents[ctx]) == 0
	s.agents[ctx] = append(s.agents[ctx], a)
	bps := s.agentBPs(a)
	tr := s.agentTrace(ctx)
	s.mu.Unlock()
	a.SetBreakpoints(bps)
	a.SetTrace(tr)
	if first {
		s.emit("Context.created", s.contextInfo(ctx))
	} else {
		s.emit("Context.changed", s.contextInfo(ctx))
	}
}

// Unregister removes an agent (its runtime closed).
func (s *Server) Unregister(a Agent) {
	ctx := a.Context()
	s.mu.Lock()
	list := s.agents[ctx]
	for i, x := range list {
		if x == a {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(s.agents, ctx)
		delete(s.paused, ctx)
	} else {
		s.agents[ctx] = list
	}
	gone := len(list) == 0
	s.mu.Unlock()
	if gone {
		s.emit("Context.destroyed", map[string]string{"id": ctx})
	} else {
		s.emit("Context.changed", s.contextInfo(ctx))
	}
}

// NotifyPaused is called by an agent that has paused: the server evaluates the context's watches
// in the top frame and tells every client.
func (s *Server) NotifyPaused(a Agent, p PausedParams) {
	p.Ctx, p.Lang = a.Context(), a.Lang()
	s.mu.Lock()
	exprs := append([]string(nil), s.watches[p.Ctx]...)
	s.mu.Unlock()
	for _, e := range exprs {
		p.Watches = append(p.Watches, watchOf(e, a.Eval(0, e)))
	}
	s.mu.Lock()
	cp := p
	s.paused[p.Ctx] = &cp
	s.mu.Unlock()
	s.emit("Debugger.paused", p)
	s.emit("Context.changed", s.contextInfo(p.Ctx))
}

// NotifyResumed is called by an agent that goes on after a pause (or whose paused run ended).
func (s *Server) NotifyResumed(a Agent) {
	ctx := a.Context()
	s.mu.Lock()
	delete(s.paused, ctx)
	s.mu.Unlock()
	s.emit("Debugger.resumed", map[string]string{"ctx": ctx})
	s.emit("Context.changed", s.contextInfo(ctx))
}

// NotifyLogpoint reports a logpoint's message, or a breakpoint that could not pause. The text
// also goes to the Console.
func (s *Server) NotifyLogpoint(a Agent, p LogpointParams) {
	p.Ctx, p.Lang = a.Context(), a.Lang()
	if h := s.o.Hub; h != nil {
		where := p.Frame.Script
		if p.Frame.Line > 0 {
			where += ":" + strconv.Itoa(p.Frame.Line)
		} else if p.Frame.Row != nil {
			where += " row " + strconv.Itoa(*p.Frame.Row)
		}
		text := "[logpoint] " + where + ": " + p.Text
		if p.WouldPause {
			text = "[would pause] " + where
			if p.Why != "" {
				text += " (" + p.Why + ")"
			}
			if p.Text != "" {
				text += ": " + p.Text
			}
		}
		_, world := ParseContextID(p.Ctx)
		if k, _ := ParseContextID(p.Ctx); k != KindWorld {
			world = ""
		}
		h.Log(devtools.LogEntry{Session: world, Level: devtools.LevelInfo, Source: p.Lang, Owner: "debugger", Text: text})
	}
	s.emit("Debugger.logpoint", p)
}

// NotifyTrace reports one trace event; a trace stops itself at MaxTrace events.
func (s *Server) NotifyTrace(ev TraceEvent) {
	s.mu.Lock()
	if !s.trace.On(ev.Kind) || (s.traceCtx != "" && s.traceCtx != ev.Ctx) {
		s.mu.Unlock()
		return
	}
	s.traced++
	full := s.traced >= s.o.MaxTrace
	s.mu.Unlock()
	if ev.T == 0 {
		ev.T = s.o.Now().UnixMicro()
	}
	s.emit("Trace.event", ev)
	if full {
		go s.stopTrace("limit") // agents are told on the loop; this call is on it
	}
}

// Tracing returns what a context traces now (an agent that was not told yet may ask).
func (s *Server) Tracing(ctx string) TraceSpec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agentTrace(ctx)
}

func (s *Server) agentTrace(ctx string) TraceSpec {
	if s.traceCtx != "" && s.traceCtx != ctx {
		return TraceSpec{}
	}
	return s.trace
}

func (s *Server) agentBPs(a Agent) []Breakpoint {
	if s.inactive {
		return nil
	}
	return ForAgent(s.bps, a.Context(), a.Lang())
}

func watchOf(expr string, r devtools.Result) Watch {
	w := Watch{Expr: expr, Error: r.Error}
	if r.Error == nil && len(r.Values) > 0 {
		v := r.Values[0]
		w.Value = &v
	}
	return w
}

// ---- contexts ----

func (s *Server) contextInfo(ctx string) ContextInfo {
	kind, name := ParseContextID(ctx)
	ci := ContextInfo{ID: ctx, Kind: kind, Name: name, State: StateIdle, Langs: []string{}}
	if kind == KindWorld {
		ci.World = name
	}
	s.mu.Lock()
	for _, a := range s.agents[ctx] {
		ci.Langs = append(ci.Langs, a.Lang())
	}
	if p := s.paused[ctx]; p != nil {
		cp := *p
		ci.Paused = &cp
		ci.State = StatePaused
	}
	s.mu.Unlock()
	if ci.State == StateIdle && s.o.Watchdog != nil && len(s.o.Watchdog.Running(ctx)) > 0 {
		ci.State = StateRunning
	}
	if ci.State == StateIdle && s.o.Contexts != nil {
		if c, ok := s.o.Contexts.Get(ctx); ok && c.State().Running {
			ci.State = StateRunning
		}
	}
	return ci
}

// Contexts lists the contexts, TF first, then the user's scripts, extensions and worlds by name.
func (s *Server) Contexts() []ContextInfo {
	s.mu.Lock()
	ids := make([]string, 0, len(s.agents))
	for id := range s.agents {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	rank := map[string]int{KindTF: 0, KindUser: 1, KindExtension: 2, KindWorld: 3}
	sort.Slice(ids, func(i, j int) bool {
		ki, _ := ParseContextID(ids[i])
		kj, _ := ParseContextID(ids[j])
		if rank[ki] != rank[kj] {
			return rank[ki] < rank[kj]
		}
		return ids[i] < ids[j]
	})
	out := make([]ContextInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.contextInfo(id))
	}
	return out
}

func (s *Server) agentsOf(ctx string) []Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Agent(nil), s.agents[ctx]...)
}

func (s *Server) agentFor(ctx, lang string) Agent {
	for _, a := range s.agentsOf(ctx) {
		if a.Lang() == lang {
			return a
		}
	}
	return nil
}

// pausedAgent is the agent of ctx that is paused.
func (s *Server) pausedAgent(ctx string) (Agent, *Error) {
	s.mu.Lock()
	p := s.paused[ctx]
	s.mu.Unlock()
	if p == nil {
		return nil, errf(ErrNotPaused, ctx+" is not paused")
	}
	if a := s.agentFor(ctx, p.Lang); a != nil {
		return a, nil
	}
	return nil, errf(ErrNotFound, "no "+p.Lang+" agent in "+ctx)
}

// run runs f on the loop.
func (s *Server) run(f func()) *Error {
	if s.o.Run == nil {
		f()
		return nil
	}
	if err := s.o.Run(f); err != nil {
		return errf(ErrUnavailable, err.Error())
	}
	return nil
}

// pushBreakpoints hands every agent its breakpoints again.
func (s *Server) pushBreakpoints() *Error {
	s.mu.Lock()
	type job struct {
		a   Agent
		bps []Breakpoint
	}
	var jobs []job
	for _, list := range s.agents {
		for _, a := range list {
			jobs = append(jobs, job{a, s.agentBPs(a)})
		}
	}
	s.mu.Unlock()
	return s.run(func() {
		for _, j := range jobs {
			j.a.SetBreakpoints(j.bps)
		}
	})
}

func (s *Server) pushTrace() *Error {
	s.mu.Lock()
	type job struct {
		a  Agent
		tr TraceSpec
	}
	var jobs []job
	for ctx, list := range s.agents {
		for _, a := range list {
			jobs = append(jobs, job{a, s.agentTrace(ctx)})
		}
	}
	s.mu.Unlock()
	return s.run(func() {
		for _, j := range jobs {
			j.a.SetTrace(j.tr)
		}
	})
}

func (s *Server) stopTrace(reason string) {
	s.mu.Lock()
	was := s.trace.Any()
	s.trace, s.traceCtx, s.traced = TraceSpec{}, "", 0
	s.mu.Unlock()
	if !was {
		return
	}
	_ = s.pushTrace()
	s.emit("Trace.stopped", map[string]string{"reason": reason})
}

// StopScript interrupts the calls running in ctx ("" = every context) through the watchdog, off
// the loop (the loop is busy running them), then ends a paused run of ctx. It returns how many
// calls were stopped.
func (s *Server) StopScript(ctx string) int {
	n := 0
	if s.o.Watchdog != nil {
		for _, c := range s.o.Watchdog.Running(ctx) {
			if c.Stop() {
				n++
				s.emit("Debugger.stopped", map[string]string{"ctx": c.Ctx(), "call": c.Name()})
			}
		}
	}
	if ctx != "" {
		if a, err := s.pausedAgent(ctx); err == nil {
			aborted := false
			_ = s.run(func() { aborted = a.Abort() })
			if aborted {
				n++
				s.emit("Debugger.stopped", map[string]string{"ctx": ctx, "call": "paused run"})
			}
		}
	}
	return n
}

// ---- sessions ----

// Session is one client of the protocol: an in-process view, the GUI's DevTools window, or a
// remote head over ext.head.
type Session struct {
	srv  *Server
	who  Principal
	send func(Message)

	mu        sync.Mutex
	closed    bool
	detach    func()
	streamFor string
}

// Connect opens a session for principal p; send receives every answer and event, in order, and
// must not block. Only the local user and heads the policy allows may connect (24 section 3.8).
func (s *Server) Connect(p Principal, send func(Message)) (*Session, error) {
	pol := PolicyOff
	if s.o.Policy != nil {
		pol = s.o.Policy()
	}
	if !Allowed(p.Role, pol) {
		return nil, errf(ErrForbidden, "debugging is not allowed for "+roleName(p.Role)+" (devtools_remote is "+string(pol)+")")
	}
	ss := &Session{srv: s, who: p, send: send}
	s.mu.Lock()
	s.sessions[ss] = struct{}{}
	s.mu.Unlock()
	return ss, nil
}

func roleName(r Role) string {
	switch r {
	case RoleLocal:
		return "the local user"
	case RoleAdmin:
		return "an admin head"
	case RoleOperator:
		return "an operator head"
	}
	return "a viewer head"
}

// Close ends the session; its stream subscription goes.
func (ss *Session) Close() {
	ss.mu.Lock()
	if ss.closed {
		ss.mu.Unlock()
		return
	}
	ss.closed = true
	d := ss.detach
	ss.detach = nil
	ss.mu.Unlock()
	if d != nil {
		d()
	}
	ss.srv.mu.Lock()
	delete(ss.srv.sessions, ss)
	ss.srv.mu.Unlock()
}

func (ss *Session) out(m Message) {
	ss.mu.Lock()
	closed := ss.closed
	ss.mu.Unlock()
	if !closed {
		ss.send(m)
	}
}

// emit sends an event to every session.
func (s *Server) emit(method string, params any) {
	raw, err := json.Marshal(params)
	if err != nil {
		return
	}
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for ss := range s.sessions {
		list = append(list, ss)
	}
	s.mu.Unlock()
	s.deliverMu.Lock()
	defer s.deliverMu.Unlock()
	for _, ss := range list {
		ss.out(Message{Method: method, Params: raw})
	}
}

// HandleJSON serves one command given as JSON.
func (ss *Session) HandleJSON(raw []byte) {
	var m Message
	if err := json.Unmarshal(raw, &m); err != nil {
		ss.out(Message{Error: errf(ErrBadRequest, "not a protocol message: "+err.Error())})
		return
	}
	ss.Handle(m)
}

// Handle serves one command and sends its answer. Call it from the transport's goroutine, never
// from the engine loop (commands wait for the loop).
func (ss *Session) Handle(m Message) {
	res, e := ss.dispatch(m.Method, m.Params)
	ans := Message{ID: m.ID}
	if e != nil {
		ans.Error = e
	} else {
		raw, err := json.Marshal(res)
		if err != nil {
			ans.Error = errf(ErrBadRequest, err.Error())
		} else {
			ans.Result = raw
		}
	}
	ss.srv.deliverMu.Lock()
	ss.out(ans)
	ss.srv.deliverMu.Unlock()
}

// Call serves a command in process and returns its result (for an in-process client that wants
// a direct answer, as wpmu's /devtools commands).
func (ss *Session) Call(method string, params any) (json.RawMessage, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	res, e := ss.dispatch(method, raw)
	if e != nil {
		return nil, e
	}
	return json.Marshal(res)
}

type ctxParams struct {
	Ctx   string   `json:"ctx"`
	Frame int      `json:"frame"`
	Expr  string   `json:"expr"`
	Exprs []string `json:"exprs"`
}

func parse(raw json.RawMessage, v any) *Error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return errf(ErrBadRequest, err.Error())
	}
	return nil
}

func (ss *Session) dispatch(method string, raw json.RawMessage) (any, *Error) {
	s := ss.srv
	switch method {
	case "Protocol.hello":
		return map[string]any{"version": Version, "domains": []string{"Protocol", "Context", "Debugger", "Trace", "Runtime", "Stream"}, "role": roleName(ss.who.Role)}, nil

	case "Context.list":
		return s.Contexts(), nil

	case "Debugger.listScripts":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		agents := s.agentsOf(p.Ctx)
		if p.Ctx == "" {
			for _, c := range s.Contexts() {
				agents = append(agents, s.agentsOf(c.ID)...)
			}
		}
		out := []Script{}
		if e := s.run(func() {
			for _, a := range agents {
				out = append(out, a.Scripts()...)
			}
		}); e != nil {
			return nil, e
		}
		return out, nil

	case "Debugger.getSource":
		var p struct {
			Ctx    string `json:"ctx"`
			Script string `json:"script"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		lang := ""
		if i := indexColon(p.Script); i > 0 {
			lang = p.Script[:i]
		}
		var agents []Agent
		if p.Ctx != "" {
			agents = s.agentsOf(p.Ctx)
		} else {
			for _, c := range s.Contexts() {
				agents = append(agents, s.agentsOf(c.ID)...)
			}
		}
		var src Source
		var err error = errf(ErrNotFound, "no script "+p.Script)
		if e := s.run(func() {
			for _, a := range agents {
				if a.Lang() != lang {
					continue
				}
				if src, err = a.Source(p.Script); err == nil {
					return
				}
			}
		}); e != nil {
			return nil, e
		}
		if err != nil {
			return nil, asErr(err)
		}
		return src, nil

	case "Debugger.setBreakpoint":
		var bp Breakpoint
		if e := parse(raw, &bp); e != nil {
			return nil, e
		}
		var en struct {
			Enabled *bool `json:"enabled"`
		}
		_ = json.Unmarshal(raw, &en)
		bp.Enabled = en.Enabled == nil || *en.Enabled
		if bp.targets() != 1 {
			return nil, errf(ErrBadRequest, "a breakpoint names exactly one of location, function, tfMacro, tfCommand")
		}
		switch bp.Lang() {
		case "lua", "js", "tf":
		default:
			return nil, errf(ErrBadRequest, "unknown language for the breakpoint (script ids start lua:, js: or tf:)")
		}
		s.mu.Lock()
		if bp.ID == "" {
			s.nextBP++
			bp.ID = "bp" + strconv.Itoa(s.nextBP)
		}
		replaced := false
		for i := range s.bps {
			if s.bps[i].ID == bp.ID {
				s.bps[i], replaced = bp, true
			}
		}
		if !replaced {
			s.bps = append(s.bps, bp)
		}
		s.mu.Unlock()
		if e := s.pushBreakpoints(); e != nil {
			return nil, e
		}
		s.emit("Debugger.breakpointsChanged", s.Breakpoints())
		return map[string]any{"breakpoint": bp}, nil

	case "Debugger.removeBreakpoint":
		var p struct {
			ID string `json:"id"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		s.mu.Lock()
		found := false
		for i := range s.bps {
			if s.bps[i].ID == p.ID || p.ID == "*" {
				found = true
			}
		}
		if p.ID == "*" {
			s.bps = nil
		} else {
			for i := range s.bps {
				if s.bps[i].ID == p.ID {
					s.bps = append(s.bps[:i:i], s.bps[i+1:]...)
					break
				}
			}
		}
		s.mu.Unlock()
		if !found && p.ID != "*" {
			return nil, errf(ErrNotFound, "no breakpoint "+p.ID)
		}
		if e := s.pushBreakpoints(); e != nil {
			return nil, e
		}
		s.emit("Debugger.breakpointsChanged", s.Breakpoints())
		return struct{}{}, nil

	case "Debugger.listBreakpoints":
		return s.Breakpoints(), nil

	case "Debugger.setBreakpointsActive":
		var p struct {
			Active bool `json:"active"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		s.mu.Lock()
		s.inactive = !p.Active
		s.mu.Unlock()
		if e := s.pushBreakpoints(); e != nil {
			return nil, e
		}
		return struct{}{}, nil

	case "Debugger.pause":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		agents := s.agentsOf(p.Ctx)
		if len(agents) == 0 {
			return nil, errf(ErrNotFound, "no context "+p.Ctx)
		}
		var err error
		if e := s.run(func() {
			for _, a := range agents {
				if x := a.Pause(); x != nil && err == nil {
					err = x
				}
			}
		}); e != nil {
			return nil, e
		}
		if err != nil {
			return nil, asErr(err)
		}
		return struct{}{}, nil

	case "Debugger.resume", "Debugger.stepInto", "Debugger.stepOver", "Debugger.stepOut":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		a, e := s.pausedAgent(p.Ctx)
		if e != nil {
			return nil, e
		}
		mode := map[string]StepMode{"Debugger.resume": Continue, "Debugger.stepInto": StepInto,
			"Debugger.stepOver": StepOver, "Debugger.stepOut": StepOut}[method]
		var err error
		if e := s.run(func() { err = a.Resume(mode) }); e != nil {
			return nil, e
		}
		if err != nil {
			return nil, asErr(err)
		}
		return struct{}{}, nil

	case "Debugger.getStack":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		a, e := s.pausedAgent(p.Ctx)
		if e != nil {
			return nil, e
		}
		var fr []Frame
		var err error
		if e := s.run(func() { fr, err = a.Stack() }); e != nil {
			return nil, e
		}
		if err != nil {
			return nil, asErr(err)
		}
		return fr, nil

	case "Debugger.getScopes":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		a, e := s.pausedAgent(p.Ctx)
		if e != nil {
			return nil, e
		}
		var sc []Scope
		var err error
		if e := s.run(func() { sc, err = a.Scopes(p.Frame) }); e != nil {
			return nil, e
		}
		if err != nil {
			return nil, asErr(err)
		}
		return sc, nil

	case "Debugger.evaluateOnFrame":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		a, e := s.pausedAgent(p.Ctx)
		if e != nil {
			return nil, e
		}
		var r devtools.Result
		if e := s.run(func() { r = a.Eval(p.Frame, p.Expr) }); e != nil {
			return nil, e
		}
		return r, nil

	case "Debugger.setWatches":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		s.mu.Lock()
		s.watches[p.Ctx] = append([]string(nil), p.Exprs...)
		s.mu.Unlock()
		out := []Watch{}
		if a, e := s.pausedAgent(p.Ctx); e == nil {
			if e := s.run(func() {
				for _, x := range p.Exprs {
					out = append(out, watchOf(x, a.Eval(0, x)))
				}
			}); e != nil {
				return nil, e
			}
		}
		return out, nil

	case "Debugger.stopScript":
		var p ctxParams
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		return map[string]int{"stopped": s.StopScript(p.Ctx)}, nil

	case "Trace.start":
		var p struct {
			Ctx    string   `json:"ctx"`
			Kinds  []string `json:"kinds"`
			Filter string   `json:"filter"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		kinds := map[string]bool{}
		for _, k := range p.Kinds {
			kinds[k] = true
		}
		if len(kinds) == 0 {
			for _, k := range []string{TraceTFMacro, TraceTFCommand, TraceLuaCall, TraceJSCall, TraceEngine} {
				kinds[k] = true
			}
		}
		s.mu.Lock()
		s.trace, s.traceCtx, s.traced = TraceSpec{Kinds: kinds, Filter: p.Filter}, p.Ctx, 0
		s.mu.Unlock()
		if e := s.pushTrace(); e != nil {
			return nil, e
		}
		return struct{}{}, nil

	case "Trace.stop":
		s.stopTrace("stopped")
		return struct{}{}, nil

	case "Runtime.evaluate":
		var p struct {
			Lang    string `json:"lang"`
			Session string `json:"session"`
			Code    string `json:"code"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		if s.o.Hub == nil {
			return nil, errf(ErrUnsupported, "no console here")
		}
		return s.o.Hub.Eval(p.Lang, p.Session, p.Code), nil

	case "Stream.subscribe":
		var p struct {
			Session string `json:"session"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		h := s.o.Hub
		if h == nil {
			return nil, errf(ErrUnsupported, "no DevTools hub here")
		}
		ss.mu.Lock()
		old := ss.detach
		ss.detach = nil
		ss.streamFor = p.Session
		ss.mu.Unlock()
		if old != nil {
			old()
		}
		snap := h.Snapshot(p.Session)
		d := h.Attach(func(m devtools.Msg) {
			if p.Session != "" && msgSession(m) != "" && msgSession(m) != p.Session {
				return
			}
			raw, err := json.Marshal(m)
			if err == nil {
				ss.out(Message{Method: "Stream.msg", Params: raw})
			}
		})
		ss.mu.Lock()
		if ss.closed {
			ss.mu.Unlock()
			d()
			return nil, errf(ErrUnavailable, "session closed")
		}
		ss.detach = d
		ss.mu.Unlock()
		return snap, nil

	case "Stream.unsubscribe":
		ss.mu.Lock()
		d := ss.detach
		ss.detach = nil
		ss.mu.Unlock()
		if d != nil {
			d()
		}
		return struct{}{}, nil

	case "Stream.clear":
		var p struct {
			Panel string `json:"panel"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		if s.o.Hub != nil {
			s.o.Hub.Clear(p.Panel)
		}
		return struct{}{}, nil

	case "Stream.setRecording":
		var p struct {
			On bool `json:"on"`
		}
		if e := parse(raw, &p); e != nil {
			return nil, e
		}
		if s.o.Hub != nil {
			s.o.Hub.SetRecording(p.On)
		}
		return struct{}{}, nil
	}
	return nil, errf(ErrBadRequest, fmt.Sprintf("unknown method %q", method))
}

// Breakpoints copies the breakpoint table.
func (s *Server) Breakpoints() []Breakpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Breakpoint{}, s.bps...)
}

func msgSession(m devtools.Msg) string {
	switch {
	case m.Net != nil:
		return m.Net.Session
	case m.Event != nil:
		return m.Event.Session
	case m.Log != nil:
		return m.Log.Session
	case m.Session != nil:
		return m.Session.Name
	}
	return ""
}

func indexColon(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == ':' {
			return i
		}
	}
	return -1
}

func asErr(err error) *Error {
	if e, ok := err.(*Error); ok {
		return e
	}
	return errf(ErrBadRequest, err.Error())
}

// Errorf makes a protocol error for an agent to return.
func Errorf(code, format string, args ...any) error {
	return errf(code, fmt.Sprintf(format, args...))
}

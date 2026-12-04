// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

// DebugAgent is the TF context's debugger (docs/design/24-execution-contexts.md, sections 3 and
// 4.2): it traces macro calls and commands, serves logpoints, and reports breakpoints on macros,
// commands and statement rows. TF has no suspension, so until phase P3 a TF breakpoint cannot
// pause: it logs "[would pause]" with the frame's parameters and locals. Its methods run on the
// engine loop.
type DebugAgent struct {
	in  *gtfparser.Interp
	srv *debug.Server
	now func() time.Time

	bps      []debug.Breakpoint
	hits     debug.Hits
	trace    debug.TraceSpec
	pauseReq bool
	calls    []time.Time
	hooked   bool
}

// NewDebugAgent makes the TF agent for in and registers it with srv; Close unregisters it.
func NewDebugAgent(in *gtfparser.Interp, srv *debug.Server) *DebugAgent {
	a := &DebugAgent{in: in, srv: srv, now: time.Now, hits: debug.Hits{}}
	srv.Register(a)
	return a
}

// Close takes the hook out and unregisters the agent.
func (a *DebugAgent) Close() {
	if a.hooked {
		a.in.SetDebugHook(nil)
		a.hooked = false
	}
	a.srv.Unregister(a)
}

// whyNoPause is the reason a TF breakpoint only logs before P3.
const whyNoPause = "TF cannot pause until execution contexts run on their own goroutines (phase P3)"

func (a *DebugAgent) Context() string { return "tf" }
func (a *DebugAgent) Lang() string    { return "tf" }

func (a *DebugAgent) Scripts() []debug.Script {
	var out []debug.Script
	for _, m := range a.in.Macros() {
		if m.Name == "" || m.Body == "" {
			continue
		}
		out = append(out, debug.Script{ID: "tf:macro/" + m.Name, Ctx: "tf", Lang: "tf", Name: m.Name,
			Lines: len(gtfparser.SplitBody(m.Body))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (a *DebugAgent) Source(id string) (debug.Source, error) {
	name, ok := strings.CutPrefix(id, "tf:macro/")
	if !ok {
		return debug.Source{}, debug.Errorf(debug.ErrNotFound, "no TF script %s", id)
	}
	m := a.in.FindMacro(name)
	if m == nil {
		return debug.Source{}, debug.Errorf(debug.ErrNotFound, "no macro %s", name)
	}
	return debug.Source{Script: id, Text: m.Body, Rows: gtfparser.SplitBody(m.Body)}, nil
}

func (a *DebugAgent) SetBreakpoints(bps []debug.Breakpoint) {
	a.bps = bps
	a.rehook()
}

func (a *DebugAgent) SetTrace(t debug.TraceSpec) {
	a.trace = t
	a.calls = a.calls[:0]
	a.rehook()
}

func (a *DebugAgent) rehook() {
	want := len(a.bps) > 0 || a.trace.On(debug.TraceTFMacro) || a.trace.On(debug.TraceTFCommand) || a.pauseReq
	if want == a.hooked {
		return
	}
	a.hooked = want
	if want {
		a.in.SetDebugHook(a.hook)
	} else {
		a.in.SetDebugHook(nil)
	}
}

// Pause makes the next TF statement report where it would pause.
func (a *DebugAgent) Pause() error {
	a.pauseReq = true
	a.rehook()
	return nil
}

func (a *DebugAgent) Resume(debug.StepMode) error {
	return debug.Errorf(debug.ErrNotPaused, "TF is not paused (%s)", whyNoPause)
}
func (a *DebugAgent) Abort() bool { return false }
func (a *DebugAgent) Stack() ([]debug.Frame, error) {
	return nil, debug.Errorf(debug.ErrNotPaused, "TF is not paused")
}
func (a *DebugAgent) Scopes(int) ([]debug.Scope, error) {
	return nil, debug.Errorf(debug.ErrNotPaused, "TF is not paused")
}
func (a *DebugAgent) Eval(int, string) devtools.Result {
	return devtools.Result{Lang: "tf", Error: &devtools.ScriptError{Message: "TF is not paused"}}
}

func (a *DebugAgent) hook(ev *gtfparser.DebugEvent) gtfparser.DebugAction {
	switch ev.Kind {
	case gtfparser.DebugCall:
		if a.trace.On(debug.TraceTFMacro) {
			a.calls = append(a.calls, a.now())
			if a.trace.Match(ev.Macro) {
				a.srv.NotifyTrace(debug.TraceEvent{Ctx: "tf", Kind: debug.TraceTFMacro, Phase: debug.PhaseCall,
					Name: ev.Macro, Depth: ev.Depth, Args: ev.Stmt, Where: ev.Cause})
			}
		}
		for i := range a.bps {
			if bp := &a.bps[i]; bp.TFMacro != nil && strings.EqualFold(bp.TFMacro.Name, ev.Macro) {
				a.hit(bp, ev)
			}
		}
	case gtfparser.DebugReturn:
		if a.trace.On(debug.TraceTFMacro) {
			var dur time.Duration
			if n := len(a.calls); n > 0 {
				dur = a.now().Sub(a.calls[n-1])
				a.calls = a.calls[:n-1]
			}
			if a.trace.Match(ev.Macro) {
				a.srv.NotifyTrace(debug.TraceEvent{Ctx: "tf", Kind: debug.TraceTFMacro, Phase: debug.PhaseReturn,
					Name: ev.Macro, Depth: ev.Depth, Dur: dur.Microseconds(), Result: ev.Result.String()})
			}
		}
	case gtfparser.DebugStmt:
		cmd := commandName(ev.Stmt)
		if a.trace.On(debug.TraceTFCommand) && cmd != "" && a.trace.Match(cmd) {
			a.srv.NotifyTrace(debug.TraceEvent{Ctx: "tf", Kind: debug.TraceTFCommand, Phase: debug.PhaseInstant,
				Name: cmd, Depth: ev.Depth, Args: ev.Stmt, Where: where(ev)})
		}
		if a.pauseReq {
			a.pauseReq = false
			a.rehook()
			a.srv.NotifyLogpoint(a, debug.LogpointParams{Frame: a.frame(ev), WouldPause: true, Why: whyNoPause,
				Text: ev.Stmt, Scopes: a.scopes()})
		}
		for i := range a.bps {
			bp := &a.bps[i]
			switch {
			case bp.TFCommand != nil && cmd != "" && strings.EqualFold(strings.TrimPrefix(bp.TFCommand.Name, "/"), cmd):
				a.hit(bp, ev)
			case bp.Location != nil && bp.Location.Row != nil && ev.Row >= 0 && *bp.Location.Row == ev.Row &&
				bp.Location.Script == "tf:macro/"+ev.Macro:
				a.hit(bp, ev)
			}
		}
	}
	return gtfparser.DebugContinue
}

func (a *DebugAgent) hit(bp *debug.Breakpoint, ev *gtfparser.DebugEvent) {
	if bp.Condition != "" {
		v, err := a.in.DebugEval(0, bp.Condition)
		if err != nil || !v.Truth() {
			return
		}
	}
	if !a.hits.Hit(bp) {
		return
	}
	p := debug.LogpointParams{BP: bp.ID, Frame: a.frame(ev)}
	if bp.IsLogpoint() {
		text, err := a.in.DebugExpand(0, bp.LogMessage)
		if err != nil {
			text = bp.LogMessage + " (" + err.Error() + ")"
		}
		p.Text = text
	} else {
		p.WouldPause, p.Why, p.Text, p.Scopes = true, whyNoPause, ev.Stmt, a.scopes()
	}
	a.srv.NotifyLogpoint(a, p)
}

func (a *DebugAgent) frame(ev *gtfparser.DebugEvent) debug.Frame {
	f := debug.Frame{Lang: "tf", Name: ev.Macro, Stmt: ev.Stmt}
	if ev.Macro != "" {
		f.Script = "tf:macro/" + ev.Macro
	}
	if ev.Row >= 0 && ev.Kind == gtfparser.DebugStmt {
		r := ev.Row
		f.Row = &r
	}
	return f
}

// scopes are the innermost frame's parameters and /let locals as trees.
func (a *DebugAgent) scopes() []debug.Scope {
	fr := a.in.DebugFrames()
	if len(fr) == 0 {
		return nil
	}
	f := fr[0]
	params := devtools.Value{Type: "object", Text: strconv.Itoa(len(f.Params)) + " params"}
	params.Children = append(params.Children, devtools.Field{Key: "%*", Value: devtools.Value{Type: "string", Text: devtools.Quote(f.Args)}})
	params.Children = append(params.Children, devtools.Field{Key: "%#", Value: devtools.Value{Type: "number", Text: strconv.Itoa(len(f.Params))}})
	for i, p := range f.Params {
		params.Children = append(params.Children, devtools.Field{Key: "%" + strconv.Itoa(i+1), Value: devtools.Value{Type: "string", Text: devtools.Quote(p)}})
	}
	for i, c := range f.Captures {
		params.Children = append(params.Children, devtools.Field{Key: "%P" + strconv.Itoa(i), Value: devtools.Value{Type: "string", Text: devtools.Quote(c)}})
	}
	locals := devtools.Value{Type: "object", Text: strconv.Itoa(len(f.Locals)) + " locals"}
	keys := make([]string, 0, len(f.Locals))
	for k := range f.Locals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		locals.Children = append(locals.Children, devtools.Field{Key: k, Value: devtools.Value{Type: "string", Text: devtools.Quote(f.Locals[k])}})
	}
	return []debug.Scope{{Kind: "tf-params", Value: params}, {Kind: "tf-locals", Value: locals}}
}

func where(ev *gtfparser.DebugEvent) string {
	if ev.Macro == "" {
		return ""
	}
	if ev.Row >= 0 {
		return ev.Macro + " row " + strconv.Itoa(ev.Row)
	}
	return ev.Macro
}

// commandName is a statement's command without the slash ("send" for "/send -w x hi"), "" for
// text sent to a world.
func commandName(stmt string) string {
	s := strings.TrimLeft(stmt, " \t")
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return ""
	}
	s = strings.TrimLeft(s[1:], "!@")
	end := strings.IndexAny(s, " \t(")
	if end >= 0 {
		s = s[:end]
	}
	return strings.ToLower(s)
}

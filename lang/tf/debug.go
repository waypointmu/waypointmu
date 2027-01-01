// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"errors"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser2/v2/engine"
	"github.com/waypointmu/gtfparser2/v2/lang"
	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/tfe"
)

// fileID starts the debugger's id of a loaded file.
const fileID = "tf:file/"

// DebugAgent is the TF context's debugger (docs/design/24-execution-contexts.md, sections 3 and
// 4.2): it traces macro calls and commands, serves logpoints, and reports breakpoints on macros,
// commands, file lines and statement rows. It attaches to the script engine's debugger while there is
// something to watch. A breakpoint, step or pause holds a run the client gave to the engine's
// queue: a typed line, a game line, a key, a timer. Where a run cannot be held (a nested or
// direct call) it logs "[would pause]". Its methods run on the engine loop.
//
// Attaching is a Go call of the host's: no script can reach it.
type DebugAgent struct {
	in  *tfe.Interp
	srv *debug.Server
	now func() time.Time

	bps      []debug.Breakpoint
	ids      map[int]*debug.Breakpoint // the engine's breakpoint numbers
	hits     debug.Hits
	trace    debug.TraceSpec
	pauseReq bool
	calls    []time.Time
	dbg      *engine.Debugger
	hooked   bool
	held     *debug.PausedParams // the stopped run
	told     bool                // the server knows
}

// NewDebugAgent makes the TF agent for in and registers it with srv; Close unregisters it.
func NewDebugAgent(in *tfe.Interp, srv *debug.Server) *DebugAgent {
	a := &DebugAgent{in: in, srv: srv, now: srv.Now, hits: debug.Hits{}}
	srv.Register(a)
	return a
}

// Close takes the hooks out and unregisters the agent.
func (a *DebugAgent) Close() {
	a.detach()
	a.srv.Unregister(a)
}

func (a *DebugAgent) detach() {
	if a.dbg != nil {
		a.dbg.Detach()
	}
	a.dbg, a.hooked = nil, false
	a.in.SetPauseHook(nil)
	if a.held != nil {
		a.release()
		a.in.Pump() // detaching lets the run go on
	}
}

func (a *DebugAgent) Context() string { return "tf" }
func (a *DebugAgent) Lang() string    { return "tf" }

// Scripts are the loaded files: the startup rc, what /load and /require read, the bundled and
// package files. Macros typed at the prompt and key bindings are not scripts.
func (a *DebugAgent) Scripts() []debug.Script {
	var out []debug.Script
	a.withDebugger(func(d *engine.Debugger) {
		for _, f := range d.Scripts() {
			if f.Hidden {
				continue
			}
			text, err := d.SourceText(f.File)
			if err != nil {
				continue
			}
			out = append(out, debug.Script{ID: fileID + f.File, Ctx: "tf", Lang: "tf", Path: f.File,
				Lines: strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1})
		}
	})
	nameScripts(out)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// nameScripts names each file as the Lua and JS lists do: a package's file by package and path, any
// other by its own name, with its folder where two share one.
func nameScripts(list []debug.Script) {
	seen := map[string]int{}
	for i := range list {
		p := filepath.ToSlash(list[i].Path)
		list[i].Name = path.Base(p)
		if _, in, ok := strings.Cut(p, "/packages/"); ok {
			list[i].Name = in
		}
		seen[list[i].Name]++
	}
	for i := range list {
		if p := filepath.ToSlash(list[i].Path); seen[list[i].Name] > 1 {
			list[i].Name = path.Join(path.Base(path.Dir(p)), path.Base(p))
		}
	}
}

// withDebugger calls f with the engine's debugger, attaching one for the call when none is.
func (a *DebugAgent) withDebugger(f func(*engine.Debugger)) {
	if a.dbg != nil {
		f(a.dbg)
		return
	}
	d, err := a.in.Engine().AttachDebugger(lang.Viewer{Name: "devtools"}, engine.DebugHooks{})
	if err != nil {
		return
	}
	defer d.Detach()
	f(d)
}

// Source is a loaded file's text, or a macro's body as statement rows: a frame of a macro that no
// file holds names it.
func (a *DebugAgent) Source(id string) (debug.Source, error) {
	if file, ok := strings.CutPrefix(id, fileID); ok {
		var text string
		err := errors.New("TF cannot be read now")
		a.withDebugger(func(d *engine.Debugger) { text, err = d.SourceText(file) })
		if err != nil {
			return debug.Source{}, debug.Errorf(debug.ErrNotFound, "%v", err)
		}
		return debug.Source{Script: id, Text: text}, nil
	}
	name, ok := strings.CutPrefix(id, "tf:macro/")
	if !ok {
		return debug.Source{}, debug.Errorf(debug.ErrNotFound, "no TF script %s", id)
	}
	m := a.in.FindMacro(name)
	if m == nil {
		return debug.Source{}, debug.Errorf(debug.ErrNotFound, "no macro %s", name)
	}
	return debug.Source{Script: id, Text: m.Body, Rows: tfe.SplitBody(m.Body)}, nil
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

// rehook attaches or detaches the engine's debugger and gives it what is watched.
func (a *DebugAgent) rehook() {
	var kinds lang.TraceKind
	if a.trace.On(debug.TraceTFMacro) {
		kinds |= lang.TraceMacro
	}
	if a.trace.On(debug.TraceTFCommand) {
		kinds |= lang.TraceCommand
	}
	if len(a.bps) == 0 && kinds == 0 && !a.pauseReq && a.held == nil {
		a.detach()
		return
	}
	if a.dbg == nil {
		d, err := a.in.Engine().AttachDebugger(lang.Viewer{Name: "devtools"}, engine.DebugHooks{
			DebugHooks: lang.DebugHooks{Stop: a.stop, Trace: a.traced}})
		if err != nil {
			a.in.Warnf("the TF debugger cannot attach: %v", err)
			return
		}
		a.dbg, a.hooked = d, true
		a.in.SetPauseHook(a.notifyPaused)
	}
	a.dbg.Trace(kinds, "")
	a.dbg.ClearBreakpoints()
	a.ids = map[int]*debug.Breakpoint{}
	for i := range a.bps {
		bp := &a.bps[i]
		var b lang.Breakpoint
		switch {
		case bp.TFMacro != nil:
			b = lang.Breakpoint{Kind: lang.BreakMacro, Name: bp.TFMacro.Name}
		case bp.TFCommand != nil:
			b = lang.Breakpoint{Kind: lang.BreakCommand, Name: bp.TFCommand.Name}
		case bp.Location != nil && strings.HasPrefix(bp.Location.Script, fileID) && bp.Location.Line > 0:
			b = lang.Breakpoint{Kind: lang.BreakLine, File: strings.TrimPrefix(bp.Location.Script, fileID),
				Line: bp.Location.Line}
		case bp.Location != nil && bp.Location.Row != nil:
			name, ok := strings.CutPrefix(bp.Location.Script, "tf:macro/")
			if !ok {
				continue
			}
			b = lang.Breakpoint{Kind: lang.BreakRow, Name: name, Row: *bp.Location.Row}
		default:
			continue
		}
		if set, err := a.dbg.SetBreakpoint(b); err == nil {
			a.ids[set.ID] = bp
		}
	}
}

// Pause stops the next TF statement that can be stopped.
func (a *DebugAgent) Pause() error {
	a.pauseReq = true
	a.rehook()
	if a.dbg != nil {
		a.dbg.Pause()
	}
	return nil
}

func (a *DebugAgent) notPaused() error {
	return debug.Errorf(debug.ErrNotPaused, "TF is not paused")
}

// release forgets the held run.
func (a *DebugAgent) release() {
	a.held = nil
	if a.told {
		a.told = false
		a.srv.NotifyResumed(a)
	}
}

func (a *DebugAgent) Resume(m debug.StepMode) error {
	if a.held == nil {
		return a.notPaused()
	}
	mode := engine.Continue
	switch m {
	case debug.StepInto:
		mode = engine.StepInto
	case debug.StepOver:
		mode = engine.StepOver
	case debug.StepOut:
		mode = engine.StepOut
	}
	if err := a.dbg.Resume(mode); err != nil {
		return debug.Errorf(debug.ErrNotPaused, "%v", err)
	}
	a.release()
	a.in.Pump() // may stop again
	return nil
}

// Abort ends the held run.
func (a *DebugAgent) Abort() bool {
	if a.held == nil {
		return false
	}
	a.dbg.Abort()
	a.release()
	a.in.Pump()
	return true
}

func (a *DebugAgent) Stack() ([]debug.Frame, error) {
	if a.held == nil {
		return nil, a.notPaused()
	}
	return a.held.Frames, nil
}

func (a *DebugAgent) Scopes(n int) ([]debug.Scope, error) {
	if a.held == nil {
		return nil, a.notPaused()
	}
	return a.scopes(n), nil
}

func (a *DebugAgent) Eval(n int, expr string) devtools.Result {
	res := devtools.Result{Lang: "tf", Code: expr}
	if a.held == nil {
		res.Error = &devtools.ScriptError{Message: "TF is not paused"}
		return res
	}
	v, err := a.dbg.Eval(n, expr)
	if err != nil {
		res.Error = &devtools.ScriptError{Message: err.Error()}
		return res
	}
	res.Values = []devtools.Value{value(v.Type, v.Value)}
	return res
}

func value(typ, text string) devtools.Value {
	if typ == "int" || typ == "float" {
		return devtools.Value{Type: "number", Text: text}
	}
	return devtools.Value{Type: "string", Text: devtools.Quote(text)}
}

// stop is a statement the engine would pause at.
func (a *DebugAgent) stop(ev lang.StopEvent) lang.DebugAction {
	var breaks []string
	for _, id := range ev.Hits {
		if bp := a.ids[id]; bp != nil && a.hit(bp, ev.Frame) {
			breaks = append(breaks, bp.ID)
		}
	}
	if ev.Reason == "pause" {
		a.pauseReq = false
	}
	if len(breaks) == 0 && ev.Reason == "breakpoint" {
		return lang.DebugContinue
	}
	if !ev.CanPause {
		p := debug.LogpointParams{Frame: a.frame(ev.Frame), WouldPause: true, Why: ev.WhyNot,
			Text: ev.Frame.Statement, Scopes: a.scopes(0)}
		if len(breaks) > 0 {
			p.BP = breaks[0]
		}
		a.srv.NotifyLogpoint(a, p)
		return lang.DebugContinue
	}
	a.held = &debug.PausedParams{Reason: ev.Reason, Breakpoints: breaks}
	return lang.DebugPause
}

// notifyPaused tells the server of a run the engine now holds.
func (a *DebugAgent) notifyPaused() {
	if a.held == nil || a.told {
		return
	}
	for i, f := range a.dbg.Frames() {
		x := a.frame(f)
		x.Index = i
		a.held.Frames = append(a.held.Frames, x)
	}
	a.told = true
	a.srv.NotifyPaused(a, *a.held)
}

func (a *DebugAgent) traced(ev lang.TraceEvent) {
	switch {
	case ev.Kind == "tf.macro" && ev.Phase == "call":
		a.calls = append(a.calls, a.now())
		if a.trace.Match(ev.Name) {
			a.srv.NotifyTrace(debug.TraceEvent{Ctx: "tf", Kind: debug.TraceTFMacro, Phase: debug.PhaseCall,
				Name: ev.Name, Depth: ev.Depth, Args: strings.Join(ev.Args, " ")})
		}
	case ev.Kind == "tf.macro" && ev.Phase == "return":
		var dur time.Duration
		if n := len(a.calls); n > 0 {
			dur = a.now().Sub(a.calls[n-1])
			a.calls = a.calls[:n-1]
		}
		if a.trace.Match(ev.Name) {
			a.srv.NotifyTrace(debug.TraceEvent{Ctx: "tf", Kind: debug.TraceTFMacro, Phase: debug.PhaseReturn,
				Name: ev.Name, Depth: ev.Depth, Dur: dur.Microseconds(), Result: ev.Result})
		}
	case ev.Kind == "tf.command":
		name := strings.ToLower(strings.TrimLeft(ev.Name, "/!@"))
		if a.trace.Match(name) {
			a.srv.NotifyTrace(debug.TraceEvent{Ctx: "tf", Kind: debug.TraceTFCommand, Phase: debug.PhaseInstant,
				Name: name, Depth: ev.Depth, Args: ev.Text})
		}
	}
}

// hit runs a breakpoint that was reached: a logpoint logs, and true says the run is to stop.
func (a *DebugAgent) hit(bp *debug.Breakpoint, at lang.Frame) bool {
	if bp.Condition != "" {
		v, err := a.dbg.Eval(0, bp.Condition)
		if err != nil || v.Value == "" || v.Value == "0" {
			return false
		}
	}
	if !a.hits.Hit(bp) {
		return false
	}
	if !bp.IsLogpoint() {
		return true
	}
	text, err := a.dbg.Expand(0, bp.LogMessage)
	if err != nil {
		text = bp.LogMessage + " (" + err.Error() + ")"
	}
	a.srv.NotifyLogpoint(a, debug.LogpointParams{BP: bp.ID, Frame: a.frame(at), Text: text})
	return false
}

// frame places at in its file's lines; what no loaded file holds (a macro typed at the prompt) is
// placed by its macro's statement row.
func (a *DebugAgent) frame(at lang.Frame) debug.Frame {
	f := debug.Frame{Lang: "tf", Name: at.Name, Stmt: at.Statement, Script: at.Script}
	if at.File != "" && at.Line > 0 && a.dbg != nil {
		if _, err := a.dbg.SourceText(at.File); err == nil {
			f.Script, f.Line = fileID+at.File, at.Line
			return f
		}
	}
	switch {
	case at.Name != "":
		f.Script = "tf:macro/" + at.Name
	case strings.HasPrefix(f.Script, fileID): // "<typed>" and the like: no file to show
		f.Script = ""
	}
	r := at.Row
	f.Row = &r
	return f
}

// scopes are frame n's parameters and /let locals as trees.
func (a *DebugAgent) scopes(n int) []debug.Scope {
	ss, err := a.dbg.Scopes(n)
	if err != nil {
		return nil
	}
	var out []debug.Scope
	for _, s := range ss {
		if s.Kind != "tf-params" && s.Kind != "tf-locals" {
			continue
		}
		v := devtools.Value{Type: "object", Text: strconv.Itoa(len(s.Vars)) + " " + strings.TrimPrefix(s.Kind, "tf-")}
		for _, x := range s.Vars {
			typ, text := "string", devtools.Quote(x.Value)
			if x.Type == "int" || x.Type == "float" {
				typ, text = "number", x.Value
			}
			if s.Kind == "tf-locals" {
				typ, text = "string", devtools.Quote(x.Value)
			}
			v.Children = append(v.Children, devtools.Field{Key: x.Name, Value: devtools.Value{Type: typ, Text: text}})
		}
		out = append(out, debug.Scope{Kind: s.Kind, Value: v})
	}
	return out
}

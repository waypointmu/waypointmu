// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/devtools"
)

// The JavaScript debugger (docs/design/24-execution-contexts.md, sections 3 and 4.3).
// modernc's QuickJS has no debugger interface, so:
//
//   - every call the engine makes into a realm is traced at the Go boundary (js.call);
//   - breakpoints and logpoints work by source instrumentation: a file with a breakpoint is loaded
//     with a statement prefixed on the breakpoint's line (or the next line where a statement may
//     begin) that evaluates the condition and the logpoint's {expressions} in the lexical scope
//     there and hands the strings to a host function. Changing a file's breakpoints restarts its
//     package so the new instrumentation takes effect (a running JS function cannot be patched);
//   - a JS breakpoint cannot pause before phase P3 (QuickJS cannot suspend a running function): it
//     is reported as "would pause".

const whyNoPauseJS = "JavaScript cannot pause until execution contexts run on their own goroutines (phase P3)"

// DebugAgent is one world's JavaScript debugger.
type DebugAgent struct {
	rt  *Runtime
	srv *debug.Server
	ctx string
	now func() time.Time

	bps   []debug.Breakpoint
	hits  debug.Hits
	trace debug.TraceSpec
	// placed is the instrumentation each realm was loaded with: file -> line -> breakpoint id
	placed map[string]map[string]map[int]string
}

// NewDebugAgent attaches a debugger agent for context ctx to a world's JS runtime.
func NewDebugAgent(rt *Runtime, ctx string, srv *debug.Server) *DebugAgent {
	a := &DebugAgent{rt: rt, srv: srv, ctx: ctx, now: srv.Now, hits: debug.Hits{}, placed: map[string]map[string]map[int]string{}}
	rt.dbg = a
	srv.Register(a)
	return a
}

// Close detaches the agent (instrumented realms keep their code until they are reloaded).
func (a *DebugAgent) Close() {
	if a.rt.dbg == a {
		a.rt.dbg = nil
	}
	a.srv.Unregister(a)
}

// Runtime is the runtime the agent debugs.
func (a *DebugAgent) Runtime() *Runtime { return a.rt }

// ScriptID is the debugger's id of a realm's file.
func ScriptID(realm, file string) string { return "js:" + realm + "/" + file }

func (a *DebugAgent) Context() string { return a.ctx }
func (a *DebugAgent) Lang() string    { return "js" }

func (a *DebugAgent) Scripts() []debug.Script {
	var out []debug.Script
	for id, r := range a.rt.realms {
		for f, src := range r.files {
			if !strings.HasSuffix(f, ".js") && !strings.HasSuffix(f, ".mjs") {
				continue
			}
			out = append(out, debug.Script{ID: ScriptID(id, f), Ctx: a.ctx, Lang: "js", Name: f, Path: id + "/" + f,
				Lines: strings.Count(src, "\n") + 1})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (a *DebugAgent) Source(id string) (debug.Source, error) {
	for rid, r := range a.rt.realms {
		for f, src := range r.files {
			if ScriptID(rid, f) == id {
				return debug.Source{Script: id, Text: src}, nil
			}
		}
	}
	return debug.Source{}, debug.Errorf(debug.ErrNotFound, "no JS script %s in %s", id, a.ctx)
}

func (a *DebugAgent) SetBreakpoints(bps []debug.Breakpoint) {
	a.bps = bps
	// restart the realms whose instrumentation no longer matches
	for id, r := range a.rt.realms {
		if r.closed || r.off || r.depth > 0 {
			continue
		}
		if !sameInstrumentation(a.placed[id], a.want(id, r.files)) {
			a.srv.NotifyLogpoint(a, debug.LogpointParams{Text: "restarting package " + id + " to apply its breakpoints"})
			src, _ := rootSource(r.files, r.entry)
			if _, err := a.rt.start(r.owner, Package{Files: r.files, Entry: r.entry}, src, nil); err != nil {
				a.rt.rs.logf("error", id, "debugger: restart failed: %v", err)
			}
		}
	}
}

func (a *DebugAgent) SetTrace(t debug.TraceSpec) { a.trace = t }

func (a *DebugAgent) Pause() error {
	return debug.Errorf(debug.ErrUnsupported, "%s", whyNoPauseJS)
}
func (a *DebugAgent) Resume(debug.StepMode) error {
	return debug.Errorf(debug.ErrNotPaused, "JavaScript is not paused (%s)", whyNoPauseJS)
}
func (a *DebugAgent) Abort() bool { return false }
func (a *DebugAgent) Stack() ([]debug.Frame, error) {
	return nil, debug.Errorf(debug.ErrNotPaused, "JavaScript is not paused")
}
func (a *DebugAgent) Scopes(int) ([]debug.Scope, error) {
	return nil, debug.Errorf(debug.ErrNotPaused, "JavaScript is not paused")
}
func (a *DebugAgent) Eval(int, string) devtools.Result {
	return devtools.Result{Lang: "js", Error: &devtools.ScriptError{Message: "JavaScript is not paused"}}
}

// want is the breakpoints (by file and requested line) that concern a realm's files.
func (a *DebugAgent) want(realm string, files map[string]string) map[string]map[int]string {
	out := map[string]map[int]string{}
	for _, b := range a.bps {
		if b.Location == nil || b.Location.Line <= 0 {
			continue
		}
		for f := range files {
			if b.Location.Script == ScriptID(realm, f) {
				if out[f] == nil {
					out[f] = map[int]string{}
				}
				out[f][b.Location.Line] = b.ID + "\x00" + b.Condition + "\x00" + b.LogMessage
			}
		}
	}
	return out
}

func sameInstrumentation(have, want map[string]map[int]string) bool {
	if len(have) != len(want) {
		return false
	}
	for f, w := range want {
		h := have[f]
		if len(h) != len(w) {
			return false
		}
		for l, s := range w {
			if h[l] != s {
				return false
			}
		}
	}
	return true
}

// instrument returns src with the breakpoints of realm's file placed, and whether it changed it.
// It records what it placed. fn is the host function's name in that realm.
func (a *DebugAgent) instrument(realm, file, src, fn string) (string, bool) {
	w := a.want(realm, map[string]string{file: src})[file]
	if a.placed[realm] == nil {
		a.placed[realm] = map[string]map[int]string{}
	}
	if len(w) == 0 {
		delete(a.placed[realm], file)
		return src, false
	}
	a.placed[realm][file] = w
	lines := strings.Split(src, "\n")
	changed := false
	for _, b := range a.bps {
		if b.Location == nil || b.Location.Script != ScriptID(realm, file) || b.Location.Line <= 0 {
			continue
		}
		at := safeLine(lines, b.Location.Line-1)
		if at < 0 {
			a.srv.NotifyLogpoint(a, debug.LogpointParams{BP: b.ID, Frame: debug.Frame{Lang: "js", Script: ScriptID(realm, file), Line: b.Location.Line},
				Text: "no statement starts on or just after this line: the breakpoint was not placed"})
			continue
		}
		lines[at] = indentOf(lines[at]) + probe(fn, b, at+1) + strings.TrimLeft(lines[at], " \t")
		changed = true
	}
	return strings.Join(lines, "\n"), changed
}

// probe is the statement placed for a breakpoint: it checks the condition and evaluates the
// logpoint's expressions in the scope where it stands, and calls the host function with strings.
func probe(fn string, b debug.Breakpoint, line int) string {
	var exprs []string
	if b.IsLogpoint() {
		debug.Interpolate(b.LogMessage, func(e string) string { exprs = append(exprs, e); return "" })
	}
	var vals []string
	for _, e := range exprs {
		vals = append(vals, "(()=>{try{return String("+e+")}catch(e){return '<'+e+'>'}})()")
	}
	cond := "true"
	if b.Condition != "" {
		cond = "(()=>{try{return !!(" + b.Condition + ")}catch(e){return false}})()"
	}
	return "if(" + cond + "){" + fn + "(" + strconv.Quote(b.ID) + "," + strconv.Itoa(line) + ",JSON.stringify([" + strings.Join(vals, ",") + "]));} "
}

// safeLine finds the line, from i and at most 3 lines on, where a statement may begin: the code
// line before it ends a statement or a block (; { } or nothing), and it does not continue an
// expression. -1 when none.
func safeLine(lines []string, i int) int {
	for at := i; at < len(lines) && at <= i+3; at++ {
		t := strings.TrimSpace(lines[at])
		if t == "" || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") {
			continue
		}
		if !startsStatement(t) {
			continue
		}
		prev := ""
		for p := at - 1; p >= 0; p-- {
			pt := strings.TrimSpace(lines[p])
			if k := strings.Index(pt, "//"); k >= 0 && !strings.Contains(pt[:k], "\"") && !strings.Contains(pt[:k], "'") && !strings.Contains(pt[:k], "`") {
				pt = strings.TrimSpace(pt[:k])
			}
			if pt != "" {
				prev = pt
				break
			}
		}
		if prev == "" || strings.HasSuffix(prev, ";") || strings.HasSuffix(prev, "{") || strings.HasSuffix(prev, "}") {
			return at
		}
	}
	return -1
}

func startsStatement(t string) bool {
	for _, p := range []string{".", ",", ")", "]", "?", ":", "+", "-", "*", "/", "%", "&", "|", "=", "<", ">", "^", "`", "else", "catch", "finally", "case ", "default:"} {
		if strings.HasPrefix(t, p) {
			return false
		}
	}
	return true
}

func indentOf(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " \t"))] }

// probeHit is the host function's work: a logpoint's message or a "would pause".
func (a *DebugAgent) probeHit(realm string, in []any) {
	if len(in) < 3 {
		return
	}
	id, _ := in[0].(string)
	line := 0
	switch v := in[1].(type) {
	case float64:
		line = int(v)
	case int:
		line = v
	case int64:
		line = int(v)
	}
	var vals []string
	switch v := in[2].(type) {
	case []any:
		for _, x := range v {
			vals = append(vals, fmt.Sprint(x))
		}
	case string: // a host that passes arrays as JSON
		vals = parseJSONStrings(v)
	}
	var bp *debug.Breakpoint
	for i := range a.bps {
		if a.bps[i].ID == id {
			bp = &a.bps[i]
		}
	}
	if bp == nil || !a.hits.Hit(bp) {
		return
	}
	fr := debug.Frame{Lang: "js", Line: line}
	if bp.Location != nil {
		fr.Script = bp.Location.Script
	}
	p := debug.LogpointParams{BP: id, Frame: fr}
	if bp.IsLogpoint() {
		k := 0
		p.Text = debug.Interpolate(bp.LogMessage, func(string) string {
			if k < len(vals) {
				k++
				return vals[k-1]
			}
			return ""
		})
	} else {
		p.WouldPause, p.Why = true, whyNoPauseJS
	}
	a.srv.NotifyLogpoint(a, p)
}

func parseJSONStrings(s string) []string {
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil
	}
	return out
}

// traceCall traces a call from the engine into a realm; the returned func ends it.
func (a *DebugAgent) traceCall(realm, name string) func() {
	kind := debug.TraceJSCall
	if !a.trace.On(kind) {
		kind = debug.TraceEngine
		if !a.trace.On(kind) {
			return nil
		}
	}
	full := "js:" + realm + ": " + name
	if !a.trace.Match(full) {
		return nil
	}
	start := a.now()
	a.srv.NotifyTrace(debug.TraceEvent{Ctx: a.ctx, Kind: kind, Phase: debug.PhaseCall, Name: full})
	return func() {
		a.srv.NotifyTrace(debug.TraceEvent{Ctx: a.ctx, Kind: kind, Phase: debug.PhaseReturn, Name: full, Dur: a.now().Sub(start).Microseconds()})
	}
}

// dbgHostName is a fresh name for a realm's probe function.
func dbgHostName() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "__wpmu_dbg_" + hex.EncodeToString(b[:])
}

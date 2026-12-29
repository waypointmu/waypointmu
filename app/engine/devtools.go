// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/net/telnet"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// Developer Tools (waypointmu docs/design/17-devtools.md): every connection's telnet tap, the
// event buses and the script logs report to the engine's devtools hub; the Developer Tools window
// (devtoolswin.go in the app) reads it and evaluates code through it.

// DevTools is the engine's developer-tools hub. Safe from any goroutine.
func (e *Engine) DevTools() *devtools.Hub { return e.dt }

func (e *Engine) initDevtools() {
	e.dt = devtools.NewHub(devtools.Options{Client: "WaypointMU " + e.o.Version})
	for _, lang := range e.devtoolsLangs() {
		e.dt.RegisterEval(lang, func(session, code string) devtools.Result { return e.devtoolsEval(lang, session, code) })
	}
}

func (e *Engine) devtoolsLangs() []string {
	if js.Available {
		return []string{"tf", "lua", "js"}
	}
	return []string{"tf", "lua"}
}

// devtoolsTap is the tap for a new connection to world.
func (e *Engine) devtoolsTap(world string) telnet.Tap {
	t := e.dt.Session(world)
	t.Reset()
	return t
}

func (e *Engine) devtoolsEvent(world, name, source string, args ...any) {
	if e.dt.Active() {
		e.dt.Event(world, name, source, args...)
	}
}

// devtoolsLog records a script message in the Console; it reports whether it belongs to a
// DevTools evaluation (shown in its result, not the game output).
func (e *Engine) devtoolsLog(lang, level, pkg, world, text string) bool {
	if e.dtEvaluating {
		return true
	}
	lv := devtools.LevelInfo
	switch level {
	case "error":
		lv = devtools.LevelError
	case "warn":
		lv = devtools.LevelWarn
	}
	msg, stack := text, []devtools.StackFrame(nil)
	if i := strings.Index(text, "\nstack traceback:"); i >= 0 {
		msg, stack = text[:i], devtools.ParseLuaStack(text[i:])
	}
	e.dt.Log(devtools.LogEntry{Session: world, Level: lv, Source: lang, Owner: pkg, Text: msg, Stack: stack})
	return false
}

// DevToolsWorlds lists the worlds the Console can evaluate in: every session, foreground first.
func (e *Engine) DevToolsWorlds() []string {
	var out []string
	_ = e.Do(func() {
		if e.fg != nil {
			out = append(out, e.fg.id())
		}
		var rest []string
		for _, s := range e.order {
			if e.fg == nil || s.id() != e.fg.id() {
				rest = append(rest, s.id())
			}
		}
		sort.Strings(rest)
		out = append(out, rest...)
	})
	return out
}

// DevToolsExport writes a capture of session ("" = all) to w.
func (e *Engine) DevToolsExport(w io.Writer, session string) error { return e.dt.Export(w, session) }

// devtoolsEval runs code on the loop as the user and waits for the result (JS may answer a moment
// later: the world's console realm loads on first use). Never call it on the loop.
func (e *Engine) devtoolsEval(lang, world, code string) devtools.Result {
	done := make(chan devtools.Result, 1)
	fail := func(msg string) devtools.Result { return devtools.Result{Error: &devtools.ScriptError{Message: msg}} }
	err := e.Do(func() {
		switch lang {
		case "lua":
			rt := e.luaRuntime(world)
			if rt == nil {
				done <- fail("Lua is off for this world (Preferences > Scripting, or /scripts on)")
				return
			}
			e.dtEvaluating = true
			r := rt.Inspect(world, code)
			e.dtEvaluating = false
			done <- r
		case "js":
			if e.scriptsDisabled(world) {
				done <- fail("scripts are off for this world (/scripts on)")
				return
			}
			if err := e.jsConsole(world, func(r *js.Realm) {
				e.dtEvaluating = true
				res := r.Inspect(code)
				e.dtEvaluating = false
				done <- res
			}); err != nil {
				done <- fail(err.Error())
			}
		case "tf":
			var v gtfparser.Value
			var err error
			run := func() {
				if expr, ok := strings.CutPrefix(strings.TrimSpace(code), "="); ok {
					v, err = e.in.EvalExpr(expr)
				} else {
					v = e.in.Exec(code)
				}
			}
			if s := e.sessions[world]; s != nil {
				e.withWorld(s, run)
			} else {
				run()
			}
			if err != nil {
				done <- fail(err.Error())
				return
			}
			done <- devtools.Result{Values: []devtools.Value{{Type: "tf", Text: v.String()}}}
		default:
			done <- fail("unknown language " + lang)
		}
	})
	if err != nil {
		return fail(err.Error())
	}
	select {
	case r := <-done:
		return r
	case <-time.After(15 * time.Second):
		return fail("no answer: the world's script runtime did not start")
	}
}

// devtoolsConnected marks a new connection in the Network timeline.
func (e *Engine) devtoolsConnected(s *session) {
	t := e.dt.Session(s.id())
	if s.conn != nil {
		t.SetStates(s.conn.OptionStates)
	}
	t.Note("connected to " + s.world.Host + " " + s.world.Port + viaAddr(s.world.Host, s.addr))
	e.devtoolsEvent(s.id(), "session.connected", "engine", s.id(), s.addr)
}

// SetFocusFunc gives scripts wpmu.ui.focus: the window carries out the /winnav operation (panel
// focus lives in the window). Call before Start.
func (e *Engine) SetFocusFunc(fn func(world, op, arg string) (any, error)) { e.focusFn = fn }

func (e *Engine) focusAPI(world, op, arg string) (any, error) {
	if e.focusFn == nil {
		return nil, errNoPanels
	}
	return e.focusFn(world, op, arg)
}

var errNoPanels = errors.New("panel focus is not available here")

// /winnav next|prev|left|right|up|down|goto <n|name>|close [panel]|world|focus [on|off|toggle]|hints|
// zoom|list|keys: panel focus (waypointmu docs/design/13-ui-api.md). Panels live in the window, so
// the operation goes to it (the "winnav" event); keys lists the bindings that run /winnav
// (cairn-tf's cairn-kbbind.tf, or the user's).
func (e *Engine) cmdWinnav(args string) {
	op, arg, _ := strings.Cut(strings.TrimSpace(args), " ")
	op = strings.ToLower(op)
	switch op {
	case "":
		e.echo("% usage: /winnav next|prev|left|right|up|down|goto <n|name>|close [panel]|world|focus [on|off|toggle]|hints|zoom|list|keys")
	case "keys":
		n := 0
		for _, b := range e.in.Bindings() {
			if strings.Contains(b.Macro.Body, "/winnav") {
				e.echo("% " + gtfparser.AsciiToPrint(b.Seq) + "  " + strings.TrimSpace(b.Macro.Body))
				n++
			}
		}
		if n == 0 {
			e.echo("% No key runs /winnav: the panel keys come with the cairn-tf library (cairn-kbbind.tf).")
		}
	default:
		_, _ = e.focusAPI(e.xworld, op, strings.TrimSpace(arg))
	}
}

func (e *Engine) setClipboard(text string) error {
	if e.old() {
		return nil
	}
	if e.o.Clipboard == nil {
		return errors.New("no clipboard here")
	}
	return e.o.Clipboard.SetClipboardText(text)
}

// /copy [lines N | selection]: the last lines of the world in front on the clipboard (the window
// selects with the mouse natively; "selection" says so).
func (e *Engine) cmdCopy(args string) {
	what, rest, _ := strings.Cut(strings.TrimSpace(args), " ")
	switch strings.ToLower(what) {
	case "", "selection", "panel":
		e.echo("% /copy: select with the mouse and use Edit > Copy (Cmd-C or Ctrl-C) in this window; /copy lines N copies the last lines.")
		return
	case "lines":
	default:
		e.echo("% usage: /copy [lines N | selection | panel]")
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(rest))
	if err != nil || n <= 0 {
		n = 1
	}
	s := e.fg
	if x := e.sessions[e.xworld]; x != nil {
		s = x
	}
	if s == nil || s.out == nil {
		e.echo("% /copy: nothing to copy.")
		return
	}
	var lines []string
	for _, l := range s.out.before(s.out.seq+1, n) {
		lines = append(lines, strings.TrimRight(l.Text(), " "))
	}
	text := strings.Join(lines, "\n")
	if err := e.setClipboard(text); err != nil {
		e.echo("% /copy: " + err.Error())
		return
	}
	e.echo(fmt.Sprintf("%% Copied %d characters.", len([]rune(text))))
}

// relayNote is the Network timeline's line for an attached world's session state.
func relayNote(relay string, s proto.SessionInfo) string {
	state := s.State
	if s.State == proto.StateEnded {
		state = "ended"
		if s.EndReason != "" {
			state += " (" + s.EndReason + ")"
		}
	}
	return "seen by this client via " + relay + ": session " + state + " (lines, GMCP and MSDP as the relay sent them here; the raw telnet bytes are on the relay)"
}

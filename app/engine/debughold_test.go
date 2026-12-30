// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/debug"
)

type dbgWatch struct {
	t  *testing.T
	ss *debug.Session
	ch chan debug.Message
}

func watchDebug(t *testing.T, e *Engine) *dbgWatch {
	t.Helper()
	w := &dbgWatch{t: t, ch: make(chan debug.Message, 512)}
	ss, err := e.DebugConnect("test", func(m debug.Message) { w.ch <- m })
	if err != nil {
		t.Fatal(err)
	}
	w.ss = ss
	t.Cleanup(ss.Close)
	return w
}

func (w *dbgWatch) call(method string, params any) json.RawMessage {
	w.t.Helper()
	raw, err := w.ss.Call(method, params)
	if err != nil {
		w.t.Fatalf("%s: %v", method, err)
	}
	return raw
}

func (w *dbgWatch) paused(what string) (p debug.PausedParams) {
	w.t.Helper()
	for {
		select {
		case m := <-w.ch:
			if m.Method == "Debugger.paused" {
				_ = json.Unmarshal(m.Params, &p)
				return p
			}
		case <-time.After(5 * time.Second):
			w.t.Fatalf("%s: not paused", what)
		}
	}
}

// DevTools' breakpoints, pause and steps hold a TF run of the app (a typed line, a game line, a
// timer) until it is told to go on, and what waited runs then.
func TestDebuggerHoldsScripts(t *testing.T) {
	e, r := newEngine(t)
	g := newFakeGame(t)
	if _, err := e.Connect(WorldSpec{Name: "dbg", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("dbg|game|Welcome to the test game.") })
	e.ExecTyped("", "/def -i two = /set step1=1%; /set step2=1%; /send -wdbg done-two")
	e.ExecTyped("", "/def -wdbg -t'You see a viewscreen.' seen = /send -wdbg seen")
	w := watchDebug(t, e)
	tf := map[string]string{"ctx": "tf"}

	// a typed line, a breakpoint on a statement, a step, then on
	row := 1
	brk := map[string]any{"location": debug.Location{Script: "tf:macro/two", Row: &row}}
	w.call("Debugger.setBreakpoint", brk)
	e.ExecTyped("", "/two")
	p := w.paused("breakpoint")
	if p.Reason != "breakpoint" || len(p.Frames) == 0 || p.Frames[0].Name != "two" {
		t.Fatalf("paused %+v", p)
	}
	if e.Var("step1") != "1" || e.Var("step2") != "" || g.received("done-two") {
		t.Fatalf("not held: step1=%q step2=%q", e.Var("step1"), e.Var("step2"))
	}
	w.call("Debugger.getStack", tf)
	w.call("Debugger.getScopes", map[string]any{"ctx": "tf", "frame": 0})
	w.call("Debugger.stepOver", tf)
	if p = w.paused("step"); p.Reason != "step" || e.Var("step2") != "1" || g.received("done-two") {
		t.Fatalf("step: %+v step2=%q", p, e.Var("step2"))
	}
	w.call("Debugger.resume", tf)
	eventually(t, r, "resumed", func() bool { return g.received("done-two") })
	w.call("Debugger.removeBreakpoint", map[string]any{"id": "bp1"})

	// the pause button, then a game line: the line shows, its trigger waits
	w.call("Debugger.pause", tf)
	e.ExecTyped("", "look")
	// (the typed line has no script statement to stop at; the game's answer has one)
	p = w.paused("pause")
	eventually(t, r, "line shown", func() bool { return r.has("dbg|game|You see a viewscreen.") })
	time.Sleep(100 * time.Millisecond)
	if g.received("seen") {
		t.Fatal("the trigger ran while paused")
	}
	// typed while paused: waits
	e.ExecTyped("", "/set later=1")
	if e.Var("later") != "" {
		t.Fatal("typed input ran while paused")
	}
	w.call("Debugger.resume", tf)
	eventually(t, r, "trigger after resume", func() bool { return g.received("seen") && e.Var("later") == "1" })

	// a bound key
	e.ExecTyped("", "/def -b'^X' onkey = /set key=1%; /set key2=1")
	w.call("Debugger.setBreakpoint", map[string]any{"tfMacro": map[string]any{"name": "onkey"}})
	_ = e.Key("", "\x18", "", 0)
	w.paused("key")
	if e.Var("key") != "" {
		t.Fatal("key not held")
	}
	w.call("Debugger.resume", tf)
	eventually(t, r, "key resumed", func() bool { return e.Var("key2") == "1" })

	// a timer
	w.call("Debugger.setBreakpoint", brk)
	e.Exec("", "/set step2=")
	e.Exec("", "/repeat -0.05 1 /two")
	p = w.paused("timer")
	if e.Var("step2") != "" {
		t.Fatal("timer not held")
	}
	w.call("Debugger.resume", tf)
	eventually(t, r, "timer resumed", func() bool { return e.Var("step2") == "1" })
}

// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

type dbgRec struct {
	mu  sync.Mutex
	got []debug.Message
}

func (c *dbgRec) send(m debug.Message) { c.mu.Lock(); c.got = append(c.got, m); c.mu.Unlock() }
func (c *dbgRec) params(method string) []json.RawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []json.RawMessage
	for _, m := range c.got {
		if m.Method == method {
			out = append(out, m.Params)
		}
	}
	return out
}

func dbgSetup(t *testing.T, opts Options) (*Runtime, *fakeHost, *debug.Server, *debug.Session, *dbgRec, *DebugAgent) {
	t.Helper()
	r, h := newRT(t, opts)
	srv := debug.NewServer(debug.Options{Hub: devtools.NewHub(devtools.Options{}), Watchdog: opts.Watchdog})
	a := NewDebugAgent(r, "world:w", srv)
	c := &dbgRec{}
	ss, err := srv.Connect(debug.Principal{Role: debug.RoleLocal}, c.send)
	if err != nil {
		t.Fatal(err)
	}
	return r, h, srv, ss, c, a
}

func scriptOf(t *testing.T, a *DebugAgent) string {
	t.Helper()
	for _, s := range a.Scripts() {
		if strings.HasSuffix(s.ID, "t") {
			return s.ID
		}
	}
	t.Fatalf("no script t in %+v", a.Scripts())
	return ""
}

func dcall(t *testing.T, ss *debug.Session, method string, params any) json.RawMessage {
	t.Helper()
	res, err := ss.Call(method, params)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return res
}

const pauseSrc = `
local base = 10
wpmu.trigger{match = "go", fn = function()
  local x = 1
  x = x + base
  wpmu.send("x=" .. x)
  x = x * 2
  wpmu.send("done " .. x)
end}
wpmu.trigger{match = "other", fn = function() wpmu.send("other") end}
`

// A breakpoint pauses the script run (it is suspended as wait() suspends it), other scripts run
// meanwhile, the paused frame's locals and upvalues can be read and evaluated, and steps and
// continue go on from where it stopped with its state intact.
func TestLuaBreakpointPausesAndSteps(t *testing.T) {
	r, h, _, ss, c, a := dbgSetup(t, Options{})
	mustLoad(t, r, pauseSrc)
	id := scriptOf(t, a)
	src := dcall(t, ss, "Debugger.getSource", map[string]any{"ctx": "world:w", "script": id})
	if !strings.Contains(string(src), "local base = 10") {
		t.Fatalf("source %s", src)
	}
	dcall(t, ss, "Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": id, "line": 6}})
	dcall(t, ss, "Debugger.setWatches", map[string]any{"ctx": "world:w", "exprs": []string{"x + 1"}})
	r.OnLine("w", line("go"), true)
	if got := sentTexts(h); len(got) != 0 {
		t.Fatalf("ran past the breakpoint: %v", got)
	}
	ps := c.params("Debugger.paused")
	if len(ps) != 1 {
		t.Fatalf("paused events %d", len(ps))
	}
	var pp debug.PausedParams
	_ = json.Unmarshal(ps[0], &pp)
	if pp.Reason != debug.ReasonBreakpoint || len(pp.Frames) == 0 || pp.Frames[0].Line != 6 || pp.Frames[0].Script != id {
		t.Fatalf("paused %+v", pp)
	}
	if len(pp.Watches) != 1 || pp.Watches[0].Value == nil || pp.Watches[0].Value.Text != "12" {
		t.Fatalf("watch %+v", pp.Watches)
	}
	// the world goes on
	r.OnLine("w", line("other"), true)
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"other"}) {
		t.Fatalf("other script blocked: %v", got)
	}
	var scopes []debug.Scope
	_ = json.Unmarshal(dcall(t, ss, "Debugger.getScopes", map[string]any{"ctx": "world:w", "frame": 0}), &scopes)
	if len(scopes) != 2 || !hasVar(scopes[0], "x", "11") || !hasVar(scopes[1], "base", "10") {
		t.Fatalf("scopes %+v", scopes)
	}
	var res devtools.Result
	_ = json.Unmarshal(dcall(t, ss, "Debugger.evaluateOnFrame", map[string]any{"ctx": "world:w", "frame": 0, "expr": "x * base"}), &res)
	if res.Error != nil || len(res.Values) != 1 || res.Values[0].Text != "110" {
		t.Fatalf("eval %+v", res)
	}
	dcall(t, ss, "Debugger.stepOver", map[string]any{"ctx": "world:w"})
	h.advance(time.Millisecond)
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"other", "x=11"}) {
		t.Fatalf("after the step: %v", got)
	}
	ps = c.params("Debugger.paused")
	_ = json.Unmarshal(ps[len(ps)-1], &pp)
	if len(ps) != 2 || pp.Reason != debug.ReasonStep || pp.Frames[0].Line != 7 {
		t.Fatalf("step paused %d %+v", len(ps), pp)
	}
	dcall(t, ss, "Debugger.removeBreakpoint", map[string]any{"id": "*"})
	dcall(t, ss, "Debugger.resume", map[string]any{"ctx": "world:w"})
	h.advance(time.Millisecond)
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"other", "x=11", "done 22"}) {
		t.Fatalf("after continue: %v", got)
	}
	if e := h.errorsLogged(); len(e) != 0 {
		t.Fatalf("errors %v", e)
	}
	if fn, _ := r.L.Hook(); fn != nil {
		t.Error("hook still installed with nothing to do")
	}
}

func hasVar(s debug.Scope, name, text string) bool {
	for _, f := range s.Value.Children {
		if f.Key == name && f.Value.Text == text {
			return true
		}
	}
	return false
}

// Under pcall the run cannot be suspended: the breakpoint is reported as "would pause" with the
// frame's locals, and the script runs on.
func TestLuaBreakpointUnderPcallLogs(t *testing.T) {
	r, h, _, ss, c, a := dbgSetup(t, Options{})
	mustLoad(t, r, `
wpmu.trigger{match = "go", fn = function()
  pcall(function()
    local y = 5
    wpmu.send("in " .. y)
  end)
end}`)
	id := scriptOf(t, a)
	dcall(t, ss, "Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": id, "line": 5}})
	r.OnLine("w", line("go"), true)
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"in 5"}) {
		t.Fatalf("sends %v", got)
	}
	lps := c.params("Debugger.logpoint")
	if len(lps) != 1 || len(c.params("Debugger.paused")) != 0 {
		t.Fatalf("logpoints %d paused %d", len(lps), len(c.params("Debugger.paused")))
	}
	var lp debug.LogpointParams
	_ = json.Unmarshal(lps[0], &lp)
	if !lp.WouldPause || !strings.Contains(lp.Why, "pcall") || len(lp.Scopes) == 0 || !hasVar(lp.Scopes[0], "y", "5") {
		t.Fatalf("logpoint %+v", lp)
	}
}

func TestLuaLogpointAndCondition(t *testing.T) {
	r, h, _, ss, c, a := dbgSetup(t, Options{})
	mustLoad(t, r, `
wpmu.trigger{match = "n *", fn = function(m)
  local n = tonumber(m[1])
  wpmu.send("got " .. n)
end}`)
	id := scriptOf(t, a)
	dcall(t, ss, "Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": id, "line": 4},
		"logMessage": "n={n} twice={n*2}", "condition": "n > 1"})
	r.OnLine("w", line("n 1"), true)
	r.OnLine("w", line("n 3"), true)
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"got 1", "got 3"}) {
		t.Fatalf("sends %v", got)
	}
	lps := c.params("Debugger.logpoint")
	if len(lps) != 1 {
		t.Fatalf("logpoints %d", len(lps))
	}
	var lp debug.LogpointParams
	_ = json.Unmarshal(lps[0], &lp)
	if lp.Text != "n=3 twice=6" || lp.WouldPause {
		t.Fatalf("logpoint %+v", lp)
	}
}

func TestLuaTrace(t *testing.T) {
	r, _, _, ss, c, _ := dbgSetup(t, Options{})
	mustLoad(t, r, `
function double(v) return v * 2 end
wpmu.trigger{match = "go", fn = function() local d = double(4) wpmu.send(tostring(d)) end}`)
	dcall(t, ss, "Trace.start", map[string]any{"kinds": []string{debug.TraceLuaCall, debug.TraceEngine}})
	r.OnLine("w", line("go"), true)
	var got []string
	for _, raw := range c.params("Trace.event") {
		var e debug.TraceEvent
		_ = json.Unmarshal(raw, &e)
		got = append(got, e.Kind+" "+e.Phase+" "+e.Name)
	}
	j := strings.Join(got, "\n")
	for _, want := range []string{"engine.call call lua:t", "lua.call call double", "lua.call return double", "engine.call return lua:t"} {
		if !strings.Contains(j, want) {
			t.Errorf("trace lacks %q:\n%s", want, j)
		}
	}
}

// "Stop this script" interrupts a running call through the watchdog, from another goroutine.
func TestLuaStopScript(t *testing.T) {
	loop := core.NewLoop(core.LoopOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	defer loop.Close()
	r, h, srv, _, _, _ := dbgSetup(t, Options{Watchdog: loop.Watchdog(), MaxInstructions: -1, Limits: Limits{Handler: core.CallLimits{Hard: time.Minute}, Alias: core.CallLimits{Hard: time.Minute}, Load: core.CallLimits{Hard: time.Minute}}})
	mustLoad(t, r, `wpmu.trigger{match = "spin", fn = function() while true do end end}`)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			if srv.StopScript("world:w") > 0 {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	start := time.Now()
	r.OnLine("w", line("spin"), true)
	<-done
	if time.Since(start) > 10*time.Second {
		t.Fatal("not stopped")
	}
	found := false
	for _, e := range h.errorsLogged() {
		found = found || strings.Contains(e, ErrStopped.Error())
	}
	if !found {
		t.Fatalf("errors %v", h.errorsLogged())
	}
	_ = errors.New
}

// A paused run can be stopped: it is never resumed.
func TestLuaAbortPaused(t *testing.T) {
	r, h, srv, ss, _, a := dbgSetup(t, Options{})
	mustLoad(t, r, pauseSrc)
	dcall(t, ss, "Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": scriptOf(t, a), "line": 6}})
	r.OnLine("w", line("go"), true)
	if n := srv.StopScript("world:w"); n != 1 {
		t.Fatalf("stopped %d", n)
	}
	h.advance(time.Second)
	if len(h.sends) != 0 || r.Waiting("") != 0 {
		t.Fatalf("sends %v waiting %d", sentTexts(h), r.Waiting(""))
	}
}

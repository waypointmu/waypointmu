// SPDX-License-Identifier: GPL-3.0-or-later

package debug

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

type fakeAgent struct {
	ctx, lang string
	bps       []Breakpoint
	trace     TraceSpec
	paused    bool
	resumed   []StepMode
	aborted   bool
	srv       *Server
}

func (a *fakeAgent) Context() string { return a.ctx }
func (a *fakeAgent) Lang() string    { return a.lang }
func (a *fakeAgent) Scripts() []Script {
	return []Script{{ID: a.lang + ":main", Ctx: a.ctx, Lang: a.lang, Name: "main", Lines: 3}}
}
func (a *fakeAgent) Source(id string) (Source, error) {
	if id != a.lang+":main" {
		return Source{}, Errorf(ErrNotFound, "no %s", id)
	}
	return Source{Script: id, Text: "a\nb\nc"}, nil
}
func (a *fakeAgent) SetBreakpoints(b []Breakpoint) { a.bps = b }
func (a *fakeAgent) SetTrace(t TraceSpec)          { a.trace = t }
func (a *fakeAgent) Pause() error {
	a.paused = true
	a.srv.NotifyPaused(a, PausedParams{Reason: ReasonPause, Frames: []Frame{{Index: 0, Lang: a.lang, Script: a.lang + ":main", Line: 2}}})
	return nil
}
func (a *fakeAgent) Resume(m StepMode) error {
	a.resumed = append(a.resumed, m)
	a.paused = false
	a.srv.NotifyResumed(a)
	return nil
}
func (a *fakeAgent) Abort() bool { was := a.paused; a.paused = false; a.aborted = was; return was }
func (a *fakeAgent) Stack() ([]Frame, error) {
	return []Frame{{Index: 0, Lang: a.lang, Name: "f", Line: 2}}, nil
}
func (a *fakeAgent) Scopes(int) ([]Scope, error) {
	return []Scope{{Kind: "local", Value: devtools.Value{Type: "table", Text: "1 key"}}}, nil
}
func (a *fakeAgent) Eval(_ int, expr string) devtools.Result {
	return devtools.Result{Values: []devtools.Value{{Type: "string", Text: "=" + expr}}}
}

type client struct {
	mu  sync.Mutex
	got []Message
}

func (c *client) send(m Message) {
	c.mu.Lock()
	c.got = append(c.got, m)
	c.mu.Unlock()
}

func (c *client) events(method string) []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []Message
	for _, m := range c.got {
		if m.Method == method {
			out = append(out, m)
		}
	}
	return out
}

func (c *client) answer(id int64) Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.got {
		if m.ID == id && m.Method == "" {
			return m
		}
	}
	return Message{}
}

func newTestServer(t *testing.T, o Options) (*Server, *sync.Mutex) {
	t.Helper()
	var loop sync.Mutex
	o.Run = func(f func()) error { loop.Lock(); defer loop.Unlock(); f(); return nil }
	return NewServer(o), &loop
}

func cmd(t *testing.T, ss *Session, c *client, id int64, method string, params any) Message {
	t.Helper()
	raw, _ := json.Marshal(params)
	ss.Handle(Message{ID: id, Method: method, Params: raw})
	return c.answer(id)
}

func TestPermissions(t *testing.T) {
	for _, tc := range []struct {
		role Role
		pol  Policy
		ok   bool
	}{
		{RoleLocal, PolicyOff, true},
		{RoleAdmin, PolicyOff, false},
		{RoleAdmin, PolicyAdmin, true},
		{RoleOperator, PolicyAdmin, false},
		{RoleOperator, PolicyOperator, true},
		{RoleViewer, PolicyOperator, false},
	} {
		s := NewServer(Options{Policy: func() Policy { return tc.pol }})
		_, err := s.Connect(Principal{Role: tc.role}, func(Message) {})
		if (err == nil) != tc.ok {
			t.Errorf("role %d policy %s: err %v, want ok=%v", tc.role, tc.pol, err, tc.ok)
		}
		if err != nil && !strings.Contains(err.Error(), ErrForbidden) {
			t.Errorf("error %v is not forbidden", err)
		}
	}
	if ParsePolicy("Operator") != PolicyOperator || ParsePolicy("yes") != PolicyOff {
		t.Error("ParsePolicy")
	}
}

func TestContextsBreakpointsAndPause(t *testing.T) {
	s, _ := newTestServer(t, Options{})
	c := &client{}
	ss, err := s.Connect(Principal{Role: RoleLocal}, c.send)
	if err != nil {
		t.Fatal(err)
	}
	lua := &fakeAgent{ctx: "world:Evennia", lang: "lua", srv: s}
	tf := &fakeAgent{ctx: "tf", lang: "tf", srv: s}
	s.Register(lua)
	s.Register(tf)
	if n := len(c.events("Context.created")); n != 2 {
		t.Fatalf("Context.created events: %d", n)
	}
	ans := cmd(t, ss, c, 1, "Context.list", nil)
	var ctxs []ContextInfo
	_ = json.Unmarshal(ans.Result, &ctxs)
	if len(ctxs) != 2 || ctxs[0].ID != "tf" || ctxs[1].Kind != KindWorld || ctxs[1].World != "Evennia" {
		t.Fatalf("contexts %+v", ctxs)
	}

	// a breakpoint goes to the agent of its language only
	ans = cmd(t, ss, c, 2, "Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": "lua:main", "line": 2}, "condition": "x > 1"})
	if ans.Error != nil {
		t.Fatal(ans.Error)
	}
	if len(lua.bps) != 1 || len(tf.bps) != 0 || !lua.bps[0].Enabled {
		t.Fatalf("lua %v tf %v", lua.bps, tf.bps)
	}
	ans = cmd(t, ss, c, 3, "Debugger.setBreakpoint", map[string]any{"tfMacro": map[string]any{"name": "heal"}, "logMessage": "hp %{hp}"})
	if ans.Error != nil || len(tf.bps) != 1 || !tf.bps[0].IsLogpoint() {
		t.Fatalf("tf bp: %v %v", ans.Error, tf.bps)
	}
	if ans := cmd(t, ss, c, 4, "Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": "lua:main", "line": 1}, "tfMacro": map[string]any{"name": "x"}}); ans.Error == nil {
		t.Fatal("two targets accepted")
	}
	cmd(t, ss, c, 5, "Debugger.setBreakpointsActive", map[string]any{"active": false})
	if len(lua.bps) != 0 {
		t.Fatal("inactive breakpoints still pushed")
	}
	cmd(t, ss, c, 6, "Debugger.setBreakpointsActive", map[string]any{"active": true})

	// watches, pause, stack, eval, step
	cmd(t, ss, c, 7, "Debugger.setWatches", map[string]any{"ctx": "world:Evennia", "exprs": []string{"hp"}})
	if ans := cmd(t, ss, c, 8, "Debugger.getStack", map[string]any{"ctx": "world:Evennia"}); ans.Error == nil || ans.Error.Code != ErrNotPaused {
		t.Fatalf("stack while running: %+v", ans)
	}
	cmd(t, ss, c, 9, "Debugger.pause", map[string]any{"ctx": "world:Evennia"})
	ps := c.events("Debugger.paused")
	if len(ps) != 1 {
		t.Fatal("no paused event")
	}
	var pp PausedParams
	_ = json.Unmarshal(ps[0].Params, &pp)
	if pp.Ctx != "world:Evennia" || len(pp.Watches) != 1 || pp.Watches[0].Value.Text != "=hp" {
		t.Fatalf("paused %+v", pp)
	}
	ctxs = s.Contexts()
	if ctxs[1].State != StatePaused {
		t.Fatalf("state %s", ctxs[1].State)
	}
	ans = cmd(t, ss, c, 10, "Debugger.evaluateOnFrame", map[string]any{"ctx": "world:Evennia", "frame": 0, "expr": "1+1"})
	if !strings.Contains(string(ans.Result), "=1+1") {
		t.Fatalf("eval %s", ans.Result)
	}
	cmd(t, ss, c, 11, "Debugger.stepOver", map[string]any{"ctx": "world:Evennia"})
	if len(lua.resumed) != 1 || lua.resumed[0] != StepOver || len(c.events("Debugger.resumed")) != 1 {
		t.Fatalf("resumed %v", lua.resumed)
	}
	ans = cmd(t, ss, c, 12, "Debugger.getSource", map[string]any{"script": "lua:main"})
	if !strings.Contains(string(ans.Result), `a\nb\nc`) {
		t.Fatalf("source %s", ans.Result)
	}
	s.Unregister(lua)
	if len(c.events("Context.destroyed")) != 1 {
		t.Fatal("no destroyed")
	}
	ss.Close()
	s.Unregister(tf)
	if len(c.events("Context.destroyed")) != 1 {
		t.Fatal("a closed session still gets events")
	}
}

func TestStopScriptUsesWatchdog(t *testing.T) {
	loop := core.NewLoop(core.LoopOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	defer loop.Close()
	wd := loop.Watchdog()
	s, _ := newTestServer(t, Options{Watchdog: wd})
	c := &client{}
	ss, _ := s.Connect(Principal{Role: RoleLocal}, c.send)
	stopped := make(chan struct{})
	call := wd.BeginIn("world:A", "lua:pkg/loop", core.CallLimits{}, func() { close(stopped) }, nil)
	other := wd.BeginIn("world:B", "lua:pkg/other", core.CallLimits{}, func() { t.Error("other context stopped") }, nil)
	defer other.End()
	if s.Contexts() != nil && len(wd.Running("world:A")) != 1 {
		t.Fatal("Running")
	}
	ans := cmd(t, ss, c, 1, "Debugger.stopScript", map[string]any{"ctx": "world:A"})
	if !strings.Contains(string(ans.Result), `"stopped":1`) {
		t.Fatalf("stop: %s %v", ans.Result, ans.Error)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("interrupt not called")
	}
	if !call.Stopped() || call.End() {
		t.Fatal("Stopped/End")
	}
	if call.Stop() {
		t.Fatal("Stop after End")
	}
	if len(c.events("Debugger.stopped")) != 1 {
		t.Fatal("no stopped event")
	}
}

func TestTraceAndLogpoint(t *testing.T) {
	hub := devtools.NewHub(devtools.Options{})
	s, _ := newTestServer(t, Options{Hub: hub, MaxTrace: 3})
	c := &client{}
	ss, _ := s.Connect(Principal{Role: RoleLocal}, c.send)
	a := &fakeAgent{ctx: "tf", lang: "tf", srv: s}
	s.Register(a)
	cmd(t, ss, c, 1, "Trace.start", map[string]any{"kinds": []string{TraceTFMacro}})
	if !a.trace.On(TraceTFMacro) || a.trace.On(TraceLuaCall) {
		t.Fatalf("trace %+v", a.trace)
	}
	s.NotifyTrace(TraceEvent{Ctx: "tf", Kind: TraceLuaCall, Name: "x"})
	for i := 0; i < 3; i++ {
		s.NotifyTrace(TraceEvent{Ctx: "tf", Kind: TraceTFMacro, Phase: PhaseCall, Name: "heal"})
	}
	if n := len(c.events("Trace.event")); n != 3 {
		t.Fatalf("trace events %d", n)
	}
	deadline := time.Now().Add(time.Second)
	for len(c.events("Trace.stopped")) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(c.events("Trace.stopped")) != 1 {
		t.Fatal("trace did not stop at its limit")
	}
	row := 2
	s.NotifyLogpoint(a, LogpointParams{BP: "bp1", Text: "hp 5", Frame: Frame{Script: "tf:macro/heal", Row: &row}, WouldPause: true, Why: "TF cannot pause before P3"})
	snap := hub.Snapshot("")
	if len(snap.Logs) != 1 || !strings.Contains(snap.Logs[0].Text, "[would pause] tf:macro/heal row 2") {
		t.Fatalf("logs %+v", snap.Logs)
	}
	if len(c.events("Debugger.logpoint")) != 1 {
		t.Fatal("no logpoint event")
	}
}

func TestStreamSubscribe(t *testing.T) {
	hub := devtools.NewHub(devtools.Options{})
	hub.RegisterEval("tf", func(session, code string) devtools.Result {
		return devtools.Result{Lang: "tf", Session: session, Code: code, Values: []devtools.Value{{Type: "string", Text: "ok"}}}
	})
	s, _ := newTestServer(t, Options{Hub: hub})
	c := &client{}
	ss, _ := s.Connect(Principal{Role: RoleLocal}, c.send)
	ans := cmd(t, ss, c, 1, "Stream.subscribe", map[string]any{"session": "A"})
	if ans.Error != nil {
		t.Fatal(ans.Error)
	}
	hub.Event("A", "gmcp.Char", "engine", 1)
	hub.Event("B", "gmcp.Char", "engine", 2)
	if n := len(c.events("Stream.msg")); n != 1 {
		t.Fatalf("stream msgs %d", n)
	}
	ans = cmd(t, ss, c, 2, "Runtime.evaluate", map[string]any{"lang": "tf", "session": "A", "code": "/echo hi"})
	if !strings.Contains(string(ans.Result), `"ok"`) {
		t.Fatalf("eval %s", ans.Result)
	}
	before := len(c.events("Stream.msg")) // the evaluation is a Console entry too
	ss.Close()
	hub.SetRecording(true)
	hub.Event("A", "x", "engine")
	if n := len(c.events("Stream.msg")); n != before {
		t.Fatal("closed session still streams")
	}
}

func TestHelpers(t *testing.T) {
	for _, tc := range []struct {
		c    string
		hits int
		want bool
	}{{"", 1, true}, {"3", 2, false}, {"3", 3, true}, {">= 2", 2, true}, {"> 2", 2, false}, {"% 2", 4, true}, {"% 2", 3, false}, {"junk", 1, true}} {
		if HitOK(tc.c, tc.hits) != tc.want {
			t.Errorf("HitOK(%q,%d)", tc.c, tc.hits)
		}
	}
	got := Interpolate("hp={hp} {{x}} {a.b}", func(e string) string { return "<" + e + ">" })
	if got != "hp=<hp> {x} <a.b>" {
		t.Errorf("Interpolate: %q", got)
	}
	if k, n := ParseContextID("world:Evennia"); k != KindWorld || n != "Evennia" {
		t.Error("ParseContextID")
	}
}

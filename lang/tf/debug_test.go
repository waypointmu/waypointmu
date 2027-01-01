// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"encoding/json"
	"github.com/waypointmu/gtfparser2/v2/engine"
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/devtools"
)

type dbgClient struct {
	mu  sync.Mutex
	got []debug.Message
}

func (c *dbgClient) send(m debug.Message) { c.mu.Lock(); c.got = append(c.got, m); c.mu.Unlock() }

func (c *dbgClient) events(method string) []json.RawMessage {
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

func call(t *testing.T, ss *debug.Session, method string, params any) json.RawMessage {
	t.Helper()
	res, err := ss.Call(method, params)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return res
}

func TestTFTrace(t *testing.T) {
	in := newInterp(t)
	hub := devtools.NewHub(devtools.Options{})
	srv := debug.NewServer(debug.Options{Hub: hub})
	a := NewDebugAgent(in, srv)
	defer a.Close()
	c := &dbgClient{}
	ss, _ := srv.Connect(debug.Principal{Role: debug.RoleLocal}, c.send)
	in.Exec("/def heal = /let n=%1%; /if (n > 1) /test 1%; /endif%; /return n * 2")
	in.Exec("/def outer = /heal 3")
	call(t, ss, "Trace.start", map[string]any{"kinds": []string{debug.TraceTFMacro, debug.TraceTFCommand}})
	in.Exec("/outer")
	evs := c.events("Trace.event")
	var got []string
	for _, raw := range evs {
		var e debug.TraceEvent
		_ = json.Unmarshal(raw, &e)
		got = append(got, e.Kind+" "+e.Phase+" "+e.Name)
		if e.Kind == debug.TraceTFMacro && e.Phase == debug.PhaseReturn && e.Name == "heal" && e.Result != "6" {
			t.Errorf("heal returned %q", e.Result)
		}
		if e.Kind == debug.TraceTFMacro && e.Phase == debug.PhaseCall && e.Name == "heal" && e.Args != "3" {
			t.Errorf("heal args %q", e.Args)
		}
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{"tf.macro call outer", "tf.macro call heal", "tf.command instant let", "tf.command instant test", "tf.command instant return", "tf.macro return heal", "tf.macro return outer"} {
		if !strings.Contains(joined, want) {
			t.Errorf("trace lacks %q:\n%s", want, joined)
		}
	}
	call(t, ss, "Trace.stop", nil)
	n := len(c.events("Trace.event"))
	in.Exec("/outer")
	if len(c.events("Trace.event")) != n {
		t.Error("traced after Trace.stop")
	}
}

func TestTFLogpointsAndBreakpoints(t *testing.T) {
	in := newInterp(t)
	hub := devtools.NewHub(devtools.Options{})
	srv := debug.NewServer(debug.Options{Hub: hub})
	a := NewDebugAgent(in, srv)
	defer a.Close()
	c := &dbgClient{}
	ss, _ := srv.Connect(debug.Principal{Role: debug.RoleLocal}, c.send)
	in.Exec("/def heal = /let n=%1%; /set healed=%n%; /return n")

	src := call(t, ss, "Debugger.getSource", map[string]any{"script": "tf:macro/heal"})
	if !strings.Contains(string(src), `"rows":["/let n=%1","/set healed=%n","/return n"]`) {
		t.Fatalf("source %s", src)
	}
	row := 1
	call(t, ss, "Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": "tf:macro/heal", "row": row}, "logMessage": "n is %n, args %*", "condition": "n > 2"})
	call(t, ss, "Debugger.setBreakpoint", map[string]any{"tfCommand": map[string]any{"name": "/return"}})
	call(t, ss, "Debugger.setBreakpoint", map[string]any{"tfMacro": map[string]any{"name": "heal"}, "hitCondition": "2"})
	// direct calls of the engine cannot be held, only queued ones (app/engine's test holds those)
	in.Engine().Exec("/heal 1", engine.Source{})
	in.Engine().Exec("/heal 5", engine.Source{})
	var lps []debug.LogpointParams
	for _, raw := range c.events("Debugger.logpoint") {
		var p debug.LogpointParams
		_ = json.Unmarshal(raw, &p)
		lps = append(lps, p)
	}
	// /heal 1: the condition fails; /return would pause. /heal 5: macro entry (2nd hit), the
	// logpoint, /return.
	var texts []string
	for _, p := range lps {
		texts = append(texts, p.BP+":"+p.Text)
	}
	if len(lps) != 4 {
		t.Fatalf("logpoints %v", texts)
	}
	if lps[0].BP != "bp2" || !lps[0].WouldPause || lps[0].Frame.Row == nil || *lps[0].Frame.Row != 2 {
		t.Errorf("first %+v", lps[0])
	}
	if lps[1].BP != "bp3" || !lps[1].WouldPause {
		t.Errorf("macro entry %+v", lps[1])
	}
	if lps[2].BP != "bp1" || lps[2].Text != "n is 5, args 5" || lps[2].WouldPause {
		t.Errorf("logpoint %+v", lps[2])
	}
	if len(lps[3].Scopes) != 2 || !strings.Contains(scopeText(lps[3].Scopes[1]), "n=\"5\"") {
		t.Errorf("scopes %+v", lps[3].Scopes)
	}
	snap := hub.Snapshot("")
	found := false
	for _, l := range snap.Logs {
		found = found || strings.Contains(l.Text, "[logpoint] tf:macro/heal row 1: n is 5")
	}
	if !found {
		t.Errorf("console %+v", snap.Logs)
	}
	call(t, ss, "Debugger.removeBreakpoint", map[string]any{"id": "*"})
	if a.hooked {
		t.Error("hook kept with no breakpoints")
	}
}

func scopeText(s debug.Scope) string {
	var b strings.Builder
	for _, f := range s.Value.Children {
		b.WriteString(f.Key + "=" + f.Value.Text + " ")
	}
	return b.String()
}

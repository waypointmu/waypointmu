// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/debug"
)

// The engine's debug server: the TF context and a world's Lua context are listed, a macro's body
// comes as statement rows, a Lua chunk loaded after the runtime started keeps its source, and a
// TF breakpoint that cannot pause is reported as "would pause".
func TestDebugServerContextsSourcesLogpoints(t *testing.T) {
	e, r := newEngine(t)
	var got []debug.Message
	gotCh := make(chan debug.Message, 256)
	ss, err := e.DebugConnect("test", func(m debug.Message) { gotCh <- m })
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	call := func(method string, params any) json.RawMessage {
		t.Helper()
		raw, err := ss.Call(method, params)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return raw
	}
	if err := e.Do(func() { e.in.Exec("/def -i dbgtest = /let x=1%; /echo -w x is %x") }); err != nil {
		t.Fatal(err)
	}
	g := newFakeGame(t)
	info, err := e.Connect(WorldSpec{Name: "dbg game", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("dbg_game|game|Welcome to the test game.") })
	if res := e.DevTools().Eval("lua", info.ID, "function onDbg(a) local b = a + 1 return b end"); res.Error != nil {
		t.Fatalf("lua: %+v", res.Error)
	}

	var ctxs []debug.ContextInfo
	_ = json.Unmarshal(call("Context.list", nil), &ctxs)
	ids := map[string]bool{}
	for _, c := range ctxs {
		ids[c.ID] = true
	}
	if !ids["tf"] || !ids[debug.ContextID(info.ID)] {
		t.Fatalf("contexts %+v", ctxs)
	}

	var src debug.Source
	_ = json.Unmarshal(call("Debugger.getSource", map[string]string{"ctx": "tf", "script": "tf:macro/dbgtest"}), &src)
	if len(src.Rows) != 2 || !strings.Contains(src.Rows[1], "/echo") {
		t.Fatalf("macro rows %+v", src)
	}

	var scripts []debug.Script
	_ = json.Unmarshal(call("Debugger.listScripts", map[string]string{"ctx": debug.ContextID(info.ID)}), &scripts)
	found := ""
	for _, s := range scripts {
		if s.Lang == "lua" {
			if raw, err := ss.Call("Debugger.getSource", map[string]string{"ctx": debug.ContextID(info.ID), "script": s.ID}); err == nil {
				var x debug.Source
				_ = json.Unmarshal(raw, &x)
				if strings.Contains(x.Text, "onDbg") {
					found = s.ID
				}
			}
		}
	}
	if found == "" {
		t.Fatalf("the console chunk's source is not kept: %+v", scripts)
	}

	// a breakpoint on a TF macro row: TF cannot pause in P1, so it logs "would pause"
	row := 1
	call("Debugger.setBreakpoint", map[string]any{"location": debug.Location{Script: "tf:macro/dbgtest", Row: &row}})
	if err := e.Do(func() { e.in.Exec("/dbgtest") }); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case m := <-gotCh:
			got = append(got, m)
			if m.Method == "Debugger.logpoint" {
				var p debug.LogpointParams
				_ = json.Unmarshal(m.Params, &p)
				if !p.WouldPause || p.Ctx != "tf" {
					t.Fatalf("logpoint %+v", p)
				}
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no Debugger.logpoint; got %d messages", len(got))
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

type jsDbgRec struct {
	mu  sync.Mutex
	got []debug.Message
}

func (c *jsDbgRec) send(m debug.Message) { c.mu.Lock(); c.got = append(c.got, m); c.mu.Unlock() }
func (c *jsDbgRec) params(method string) []json.RawMessage {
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

const jsDbgSrc = `export function start() {
  wpmu.events.on("hp", (v) => {
    const half = v / 2;
    let label = "hp";
    wpmu.events.raise("seen", label + half);
  });
}`

func TestJSLogpointsByInstrumentation(t *testing.T) {
	g := newRig(t, nil)
	srv := debug.NewServer(debug.Options{Hub: devtools.NewHub(devtools.Options{}), Run: func(f func()) error { f(); return nil }})
	a := NewDebugAgent(g.rs.World("w"), "world:w", srv)
	defer a.Close()
	c := &jsDbgRec{}
	ss, _ := srv.Connect(debug.Principal{Role: debug.RoleLocal}, c.send)
	g.mustLoad("w", "hp", jsDbgSrc)
	g.loop.RunUntilIdle()
	id := ScriptID("hp", "main.js")
	var scripts []debug.Script
	raw, _ := ss.Call("Debugger.listScripts", map[string]string{"ctx": "world:w"})
	_ = json.Unmarshal(raw, &scripts)
	if len(scripts) != 1 || scripts[0].ID != id {
		t.Fatalf("scripts %+v", scripts)
	}
	if _, err := ss.Call("Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": id, "line": 5},
		"logMessage": "half={half} label={label} bad={nope}", "condition": "v > 10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ss.Call("Debugger.setBreakpoint", map[string]any{"location": map[string]any{"script": id, "line": 4}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ss.Call("Trace.start", map[string]any{"kinds": []string{debug.TraceJSCall}}); err != nil {
		t.Fatal(err)
	}
	g.loop.RunUntilIdle()
	g.rs.Raise("w", "hp", 4)
	g.rs.Raise("w", "hp", 30)
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("seen"); !ok || r.args[0] != "hp2" {
		t.Fatalf("handler did not run as before: %v %v; logs %v", r, ok, g.logs)
	}
	var texts []string
	var would int
	for _, raw := range c.params("Debugger.logpoint") {
		var p debug.LogpointParams
		_ = json.Unmarshal(raw, &p)
		if p.WouldPause {
			would++
			continue
		}
		if p.BP != "" {
			texts = append(texts, p.Text)
		}
	}
	if would != 2 {
		t.Errorf("would-pause reports %d, want 2", would)
	}
	if len(texts) != 1 || !strings.HasPrefix(texts[0], "half=15 label=hp bad=<ReferenceError") {
		t.Fatalf("logpoints %q; logs %v", texts, g.logs)
	}
	if len(c.params("Trace.event")) == 0 {
		t.Error("no js.call trace")
	}
}

func TestJSSafeLine(t *testing.T) {
	lines := strings.Split("let a = 1 +\n  2;\nfoo()\n  .bar();\nif (x) {\n} else {\n  y();\n}", "\n")
	for _, tc := range []struct{ in, want int }{{0, 0}, {1, 2}, {3, 4}, {5, 5}} {
		if got := safeLine(lines, tc.in); got != tc.want {
			t.Errorf("safeLine(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

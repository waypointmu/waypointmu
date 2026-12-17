// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/core"
)

// Execution contexts P2 (contexts.go): the TF context is open from the start, a world's Lua state
// opens the world's context, game lines go through the line sequencer (counted per world, hits
// when the world has scripts) and the world's state is published.
func TestContextsLinePipeline(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "ctx", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("ctx|game|The hull is breached.") })
	var ids []string
	var st core.LineStats
	_ = e.Do(func() {
		for _, c := range e.Contexts().List() {
			ids = append(ids, c.ID)
		}
		st = e.ctx.lines.Stats("ctx")
	})
	if len(ids) != 1 || ids[0] != "tf" {
		t.Fatalf("contexts before any script: %v", ids)
	}
	if st.Lines < 2 || st.Hits != 0 {
		t.Fatalf("stats before scripts %+v", st)
	}
	if ws := e.WorldState("ctx"); ws == nil || !ws.Connected || ws.World != "ctx" {
		t.Fatalf("world state %+v", ws)
	}

	var inCtx string
	_ = e.Do(func() {
		e.luaRuntime("ctx").Exec("ctx", `wpmu.trigger{match = "Bridge", fn = function() wpmu.echo("lua saw it") end}`)
	})
	e.Head().SendLine("ctx", "look")
	eventually(t, r, "lua trigger", func() bool { return r.has("lua saw it") })
	_ = e.Do(func() {
		if c, ok := e.Contexts().World("ctx"); ok {
			inCtx = c.ID()
		}
		st = e.ctx.lines.Stats("ctx")
	})
	if inCtx != "world:ctx" {
		t.Fatalf("world context %q", inCtx)
	}
	if st.Hits < 1 {
		t.Fatalf("no hits after a trigger: %+v", st)
	}
}

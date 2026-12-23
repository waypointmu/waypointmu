// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"
	"time"
)

// The scripting entries of the table (abi/scripts.go) as Lua calls them: the JS forms
// (timer.after in milliseconds, events, triggers.add, line.*, stats) next to the older Lua ones.
func TestABIScriptEntriesInLua(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  local fired = 0
	  wpmu.timer.after(50, function() wpmu.log("after") end)
	  local every = wpmu.timer.every(100, function() fired = fired + 1 end)
	  wpmu.events.on("custom", function(a, b) wpmu.log("event " .. a .. b) end)
	  wpmu.events.raise("custom", "x", "y")
	  local id = wpmu.triggers.add{pattern = "^boom", style = "regex", fn = function(m)
	    wpmu.log("text " .. wpmu.line.text())
	    wpmu.line.gag()
	  end}
	  wpmu.triggers.add{pattern = "off", fn = function() wpmu.log("never") end}
	  local s = wpmu.stats()
	  wpmu.log("stats " .. s.triggers.total .. " " .. s.timers.total)
	  -- the older forms still run
	  wpmu.after(0.2, function() wpmu.log("old after") end)
	  _G.every = every
	`)
	if lt := h.logText(); !strings.Contains(lt, "event xy") || !strings.Contains(lt, "stats 2 2") {
		t.Fatalf("log: %q", lt)
	}
	if err := r.Exec("w", `assert(wpmu.echo("hello"))`); err != nil {
		t.Fatal(err)
	}
	if !echoed(h, "hello") {
		t.Fatal("echo did not show")
	}
	res := r.OnLine("w", line("boom here"), true)
	if !res.Gag || !strings.Contains(h.logText(), "text boom here") {
		t.Fatalf("gag %v, log %q", res.Gag, h.logText())
	}
	res = r.OnLine("w", line("quiet"), true)
	if res.Gag {
		t.Fatal("a line that matches nothing was gagged")
	}
	h.advance(60 * time.Millisecond)
	if !strings.Contains(h.logText(), "after") {
		t.Fatalf("timer.after did not fire: %q", h.logText())
	}
	h.advance(300 * time.Millisecond)
	if !strings.Contains(h.logText(), "old after") {
		t.Fatalf("wpmu.after did not fire: %q", h.logText())
	}
	if err := r.Exec("w", `wpmu.timer.cancel(_G.every); wpmu.log("fired " .. tostring(rawget(_G, "n")))`); err != nil {
		t.Fatal(err)
	}
	// triggers.enable switches a trigger off and on
	mustLoad(t, r, `
	  local id = wpmu.triggers.add{pattern = "^zap", style = "regex", fn = function() wpmu.log("zapped") end}
	  wpmu.triggers.enable(id, false)
	  wpmu.timer.after(1000, function() wpmu.triggers.enable(id, true) end)
	`)
	r.OnLine("w", line("zap one"), true)
	if strings.Contains(h.logText(), "zapped") {
		t.Fatal("a switched-off trigger fired")
	}
	h.advance(2 * time.Second)
	r.OnLine("w", line("zap two"), true)
	if !strings.Contains(h.logText(), "zapped") {
		t.Fatalf("a switched-on trigger did not fire: %q", h.logText())
	}
}

// wpmu.ui.target(address) in Lua: the handle over the shared target entries, dot or colon.
func TestLuaUITargetHandle(t *testing.T) {
	r, h := newRT(t, Options{Front: "gui"})
	if err := r.Exec("w", `
	  local t = wpmu.ui.target("shell:status.left")
	  assert(t.put("a", {items = {{id = "go", label = "Go", run = function() wpmu.log("clicked") end}}}))
	  assert(t:put("b", {items = {{id = "x", label = "X", run = function() end}}}))
	  wpmu.log("n " .. #t.list())
	  assert(t:remove("b"))
	  wpmu.log("m " .. #t:list())
	  local need = t:need()
	  wpmu.log("need " .. need.permission)
	`); err != nil {
		t.Fatal(err)
	}
	if lt := h.logText(); !strings.Contains(lt, "n 2") || !strings.Contains(lt, "m 1") || !strings.Contains(lt, "need ui:slot:status.left") {
		t.Fatalf("log: %q", lt)
	}
	if es := r.Slots("w"); len(es) != 1 || es[0].ID != "a" {
		t.Fatalf("slots: %+v", es)
	}
}

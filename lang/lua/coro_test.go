// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

func sentTexts(h *fakeHost) []string {
	out := []string{}
	for _, s := range h.sends {
		out = append(out, s.text)
	}
	return out
}

// A script that sleeps yields: the call returns at once, other lines and scripts run meanwhile,
// and the script goes on later with its locals intact.
func TestSleepSuspendsWithoutBlocking(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  wpmu.trigger{match = "go *", fn = function(m)
	    local who = m[1]
	    wpmu.send("start " .. who)
	    wpmu.sleep(100)
	    wpmu.send("end " .. who)
	  end}
	  wpmu.trigger{match = "other", fn = function() wpmu.send("other") end}
	`)
	r.OnLine("w", line("go A"), true)
	r.OnLine("w", line("other"), true)
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"start A", "other"}) {
		t.Fatalf("before the delay: %v", got)
	}
	if n := r.Waiting(""); n != 1 {
		t.Fatalf("waiting %d", n)
	}
	h.advance(99 * time.Millisecond)
	if len(h.sends) != 2 {
		t.Fatalf("resumed early: %v", sentTexts(h))
	}
	h.advance(time.Millisecond)
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"start A", "other", "end A"}) {
		t.Fatalf("after the delay: %v", got)
	}
	if n := r.Waiting(""); n != 0 {
		t.Fatalf("still waiting %d", n)
	}
	if e := h.errorsLogged(); len(e) != 0 {
		t.Fatalf("errors: %v", e)
	}
}

// Scripts resume in deadline order, equal deadlines in the order they started waiting; each keeps
// its own state, and a script may wait more than once.
func TestSleepResumeOrderAndState(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  wpmu.trigger{match = "go * *", fn = function(m)
	    local name, ms, n = m[1], tonumber(m[2]), 0
	    for i = 1, 2 do
	      wpmu.sleep(ms)
	      n = n + 1
	      wpmu.send(name .. n)
	    end
	  end}
	`)
	r.OnLine("w", line("go A 30"), true)
	r.OnLine("w", line("go B 20"), true)
	r.OnLine("w", line("go C 30"), true)
	h.advance(time.Second)
	want := []string{"B1", "A1", "C1", "B2", "A2", "C2"} // B at 20, 40; A and C at 30, 60
	if got := sentTexts(h); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Unloading the script (a package disabled or uninstalled), reloading or closing the runtime
// while it waits means it is never resumed.
func TestSleepDroppedWhenOwnerGoes(t *testing.T) {
	for _, how := range []string{"unload", "reload", "close"} {
		t.Run(how, func(t *testing.T) {
			r, h := newRT(t, Options{})
			if err := r.LoadString("pkg", `wpmu.trigger{match = "go", fn = function()
				wpmu.send("start"); wpmu.sleep(50); wpmu.send("resumed") end}`); err != nil {
				t.Fatal(err)
			}
			r.OnLine("w", line("go"), true)
			switch how {
			case "unload":
				r.Unload("pkg")
			case "reload":
				_ = r.Reload()
			case "close":
				r.Close()
			}
			if n := r.Waiting(""); n != 0 {
				t.Fatalf("waiting %d after %s", n, how)
			}
			h.advance(time.Second)
			if got := sentTexts(h); !reflect.DeepEqual(got, []string{"start"}) {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// Where the coroutine cannot yield, sleep is a clear error, never a block.
func TestSleepRefusedWhereItCannotYield(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  wpmu.trigger{match = "pcall", fn = function()
	    local ok, err = pcall(wpmu.sleep, 10)
	    wpmu.send(tostring(ok) .. " " .. err)
	  end}
	  wpmu.trigger{match = "sort", fn = function()
	    local ok, err = pcall(function()
	      local t = {3, 1, 2}
	      table.sort(t, function(a, b) wpmu.sleep(1) return a < b end)
	    end)
	    wpmu.send("sort " .. tostring(ok))
	  end}
	  wpmu.trigger{match = "meta", fn = function()
	    local t = setmetatable({}, {__index = function() wpmu.sleep(1) end})
	    local x = t.x
	  end}
	  wpmu.trigger{match = "co", fn = function()
	    local co = coroutine.create(function() wpmu.sleep(1) end)
	    local ok, err = coroutine.resume(co)
	    wpmu.send("co " .. tostring(ok) .. " " .. err)
	  end}
	  wpmu.trigger{match = "top", fn = function()
	    wpmu.send("running " .. tostring(coroutine.running()))
	    local ok, err = pcall(coroutine.yield)
	    wpmu.send("yield " .. tostring(ok))
	  end}
	`)
	start := time.Now()
	for _, l := range []string{"pcall", "sort", "meta", "co", "top"} {
		r.OnLine("w", line(l), true)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("blocked")
	}
	got := sentTexts(h)
	if len(got) != 5 ||
		!strings.HasPrefix(got[0], "false ") || !strings.Contains(got[0], "wpmu.sleep() can't be used here: inside pcall") ||
		got[1] != "sort false" ||
		!strings.HasPrefix(got[2], "co false ") || !strings.Contains(got[2], "inside a coroutine the script made") ||
		got[3] != "running nil" || got[4] != "yield false" {
		t.Fatalf("got %q", got)
	}
	errs := h.errorsLogged()
	if len(errs) != 1 || !strings.Contains(errs[0], "wpmu.sleep() can't be used here: inside pcall, a metamethod") {
		t.Fatalf("errors %q", errs)
	}
	if r.Waiting("") != 0 {
		t.Fatal("a refused sleep left a waiter")
	}
}

// script_max_waits_package and script_max_waits cap the scripts waiting at once;
// script_max_wait_time caps one run's waiting in all.
func TestSleepLimits(t *testing.T) {
	r, h := newRT(t, Options{Script: core.ScriptLimits{MaxWaits: 3, MaxWaitsPackage: 2, MaxWaitTime: core.Duration(time.Second)}})
	for _, p := range []string{"a", "b"} {
		if err := r.LoadString(p, `wpmu.trigger{match = "`+p+`", fn = function() wpmu.sleep(100); wpmu.send("`+p+`") end}`); err != nil {
			t.Fatal(err)
		}
	}
	mustLoad(t, r, `wpmu.trigger{match = "long", fn = function()
	  wpmu.sleep(600); wpmu.send("half"); wpmu.sleep(600); wpmu.send("never") end}`)
	for _, l := range []string{"a", "a", "a", "b", "b"} {
		r.OnLine("w", line(l), true)
	}
	errs := h.errorsLogged()
	if r.Waiting("") != 3 || len(errs) != 2 ||
		!strings.Contains(errs[0], "2 scripts of a are already waiting (script_max_waits_package)") ||
		!strings.Contains(errs[1], "3 scripts are already waiting in this world (script_max_waits)") {
		t.Fatalf("waiting %d, errors %q", r.Waiting(""), errs)
	}
	h.advance(time.Second)
	r.OnLine("w", line("long"), true)
	h.advance(2 * time.Second)
	errs = h.errorsLogged()
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"a", "a", "b", "half"}) ||
		!strings.Contains(errs[len(errs)-1], "over script_max_wait_time") {
		t.Fatalf("got %v, errors %q", got, errs)
	}
}

// A resumed run is under a fresh instruction budget, and a budget breach after a wait ends it.
func TestSleepResumeHasItsOwnBudget(t *testing.T) {
	r, h := newRT(t, Options{MaxInstructions: 200_000})
	mustLoad(t, r, `wpmu.trigger{match = "go", fn = function()
	  local n = 0
	  for i = 1, 6000 do n = n + i end
	  wpmu.sleep(10)
	  for i = 1, 6000 do n = n + i end
	  wpmu.send("ok " .. n)
	  wpmu.sleep(10)
	  while true do end
	end}`)
	r.OnLine("w", line("go"), true)
	h.advance(time.Second)
	errs := h.errorsLogged()
	if got := sentTexts(h); !reflect.DeepEqual(got, []string{"ok 36006000"}) || len(errs) != 1 || !strings.Contains(errs[0], "instruction budget") {
		t.Fatalf("got %v, errors %q", got, errs)
	}
}

// wpmu.http.fetch suspends the script until the response, then returns it.
func TestHTTPFetchSuspends(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `wpmu.trigger{match = "go", fn = function()
	  local resp, err = wpmu.http.fetch("https://example.invalid/")
	  wpmu.send("got " .. tostring(err))
	end}`)
	r.OnLine("w", line("go"), true)
	if len(h.sends) != 0 || r.Waiting("") != 1 {
		t.Fatalf("sends %v waiting %d", sentTexts(h), r.Waiting(""))
	}
	h.advance(time.Millisecond)
	if got := sentTexts(h); len(got) != 1 || !strings.HasPrefix(got[0], "got ") || got[0] == "got nil" {
		t.Fatalf("got %v", got)
	}
}

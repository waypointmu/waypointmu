// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"context"
	"strings"
	"testing"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

func gameLine(s string) proto.Line { return proto.Line{Spans: []proto.Span{{S: s}}} }

// wait() in one world's trigger suspends that script only: on a real engine loop, a second
// world's lines and another script of the same world run at once, and the waiting script resumes
// after its delay with its state.
func TestWaitDoesNotHoldTheLoop(t *testing.T) {
	loop := core.NewLoop(core.LoopOptions{})
	rtA, mA, hA := newTestLayer(t)
	rtB, mB, hB := newTestLayer(t)
	hA.loop, hB.loop = loop, loop
	run(t, rtA, mA, `tempTrigger("slow", function() local mine = line; wait(400); slowDone = mine end)
	                tempTrigger("other", function() otherDone = true end)`)
	run(t, rtB, mB, `tempTrigger("fast", function() fastDone = true end)`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = loop.Run(ctx) }()
	defer func() { _ = loop.Close() }()
	on := func(fn func()) {
		t.Helper()
		if err := loop.Do(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	on(func() { rtA.OnLine("w", gameLine("slow one"), true) })
	on(func() {
		rtB.OnLine("w", gameLine("fast"), true)
		rtA.OnLine("w", gameLine("other"), true)
	})
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("the loop was held %v", d)
	}
	on(func() {
		if mB.env.RawGetString("fastDone") != glua.LTrue || mA.env.RawGetString("otherDone") != glua.LTrue ||
			mA.env.RawGetString("slowDone") != glua.LNil {
			t.Fatalf("fast %v other %v slow %v", mB.env.RawGetString("fastDone"), mA.env.RawGetString("otherDone"), mA.env.RawGetString("slowDone"))
		}
	})
	var got glua.LValue = glua.LNil
	for time.Since(start) < 3*time.Second && got == glua.LNil {
		time.Sleep(10 * time.Millisecond)
		on(func() { got = mA.env.RawGetString("slowDone") })
	}
	if d := time.Since(start); got.String() != "slow one" || d < 400*time.Millisecond {
		t.Fatalf("slow resumed with %v after %v", got, d)
	}
}

// After a wait the trigger's script sees the matches and line it fired with, even when other
// lines fired triggers meanwhile.
func TestWaitKeepsTheTriggerState(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `tempRegexTrigger("^hit (\\w+)$", function()
	  local before = matches[2]
	  wait(100)
	  got = (got or "") .. before .. "=" .. matches[2] .. "/" .. line .. ";"
	end)`)
	rt.OnLine("w", gameLine("hit orc"), true)
	h.advance(50 * time.Millisecond)
	rt.OnLine("w", gameLine("hit elf"), true)
	h.advance(time.Second)
	if got := m.env.RawGetString("got").String(); got != "orc=orc/hit orc;elf=elf/hit elf;" {
		t.Fatalf("got %q", got)
	}
}

// Mudlet's argument errors stay; where the script cannot be suspended wait is an error, never a
// sleep.
func TestWaitErrors(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	for code, want := range map[string]string{
		`wait()`:                            "wait: wrong number of arguments",
		`wait("soon")`:                      "wait: bad argument #1 type",
		`return select(2, pcall(wait, 10))`: "wait() can't be used here: inside pcall",
	} {
		if strings.HasPrefix(code, "return") {
			if v := eval(t, rt, m, "(function() "+code+" end)()"); !strings.Contains(v.String(), want) {
				t.Errorf("%s: %v", code, v)
			}
			continue
		}
		err := rt.Run(m.env, "test", "=test", code)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", code, err)
		}
	}
}

// A package disabled or uninstalled while one of its scripts waits never resumes it.
func TestWaitDroppedWithItsPackage(t *testing.T) {
	rt, m, h := newTestLayer(t)
	rec := mpkg.Record{Name: "p"}
	if err := rt.Run(m.env, rec.Owner(), "=p", `tempTimer(0.1, function() wait(100); pkgResumed = true end)`); err != nil {
		t.Fatal(err)
	}
	h.advance(150 * time.Millisecond)
	if n := rt.Waiting(rec.Owner()); n != 1 {
		t.Fatalf("waiting %d", n)
	}
	m.Unload(rec, false)
	if n := rt.Waiting(""); n != 0 {
		t.Fatalf("waiting %d after unload", n)
	}
	h.advance(time.Second)
	if v := m.env.RawGetString("pkgResumed"); v != glua.LNil {
		t.Fatalf("resumed: %v", v)
	}
}

// Outside test mode waitForEvent suspends the script until the event (its arguments returned) or
// the timeout (nil and Mudlet's message).
func TestWaitForEventSuspends(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `tempTimer(0, function() evName, evArg = waitForEvent("myEvent", 1000) end)
	               tempTimer(0, function() _, timedOut = waitForEvent("never", 200) end)`)
	h.advance(time.Millisecond)
	if n := rt.Waiting(""); n != 2 {
		t.Fatalf("waiting %d", n)
	}
	run(t, rt, m, `raiseEvent("myEvent", "x")`)
	h.advance(time.Millisecond)
	if m.env.RawGetString("evName").String() != "myEvent" || m.env.RawGetString("evArg").String() != "x" {
		t.Fatalf("got %v %v", m.env.RawGetString("evName"), m.env.RawGetString("evArg"))
	}
	h.advance(time.Second)
	if got := m.env.RawGetString("timedOut").String(); got != "waitForEvent: timed out after 200ms waiting for event 'never'" {
		t.Fatalf("timeout: %q", got)
	}
	if n := rt.Waiting(""); n != 0 || len(m.waits) != 0 {
		t.Fatalf("left waiting %d / %d", n, len(m.waits))
	}
}

var _ = lua.NoTimeout

// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"strings"
	"testing"
)

// TestAliasRunaway: an alias that expands into itself is stopped at 50 levels, as Mudlet does
// (Alias_spec "runaway recursion"): the command past the cap goes to the game once, unexpanded,
// and an error is shown. It used to run the Lua call stack out and break the state.
func TestAliasRunaway(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `
		fired = 0
		id = tempAlias("^again$", function() fired = fired + 1; expandAlias("again", false) end)
		expandAlias("again", false)
		killAlias(id)
		twice = 0
		id2 = tempAlias("^twice$", function()
			twice = twice + 1
			if twice > 1000 then killAlias(id2) return end
			expandAlias("twice", false); expandAlias("twice", false)
		end)
		expandAlias("twice", false)
		killAlias(id2)
		ok = select("#", pcall(function() return 1, 2 end))`)
	if got := eval(t, rt, m, "fired").String(); got != "50" {
		t.Errorf("fired %s times, want 50", got)
	}
	if got := eval(t, rt, m, "twice").String(); got != "99" {
		t.Errorf("the branching alias fired %s times, want 99", got)
	}
	if strings.Join(h.sent, ";") != "again;twice;twice" {
		t.Errorf("sent %q, want each call past the cap once", h.sent)
	}
	h.advance(0)
	if got := strings.Join(h.echoed(), "\n"); !strings.Contains(got, `Alias processing stopped to prevent a crash: "again"`) {
		t.Errorf("no error shown: %q", got)
	}
	if eval(t, rt, m, "ok").String() != "3" {
		t.Error("the Lua state is broken after the runaway")
	}
}

// TestFeedTriggersRunaway: a trigger that feeds its own line is stopped with a catchable error
// (Trigger_spec "still lets another trigger on the same line feed after a runaway is stopped").
func TestFeedTriggersRunaway(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		fired, otherSends = 0, 0
		runaway = tempRegexTrigger("^runaway_(start|again)$", function()
			fired = fired + 1
			if fired > 1000 then disableTrigger(runaway) return end
			pcall(feedTriggers, "runaway_again\nrunaway_again\n")
		end)
		other = tempRegexTrigger("^runaway_start$", function() otherSends = otherSends + 1 end)
		feedTriggers("\nrunaway_start\n")
		killTrigger(runaway); killTrigger(other)
		ok, err = pcall(function()
			local t = tempTrigger("self", function() feedTriggers("self\n") end)
			feedTriggers("self\n")
			killTrigger(t)
		end)
		after = select("#", pcall(function() return 1, 2 end))`)
	if n, _ := strconv.Atoi(eval(t, rt, m, "fired").String()); n >= 1000 || n < 50 {
		t.Errorf("the runaway fired %d times", n)
	}
	if eval(t, rt, m, "otherSends").String() != "1" {
		t.Error("the other trigger on the outer line did not run once")
	}
	if eval(t, rt, m, "after").String() != "3" {
		t.Error("the Lua state is broken after the runaway")
	}
}

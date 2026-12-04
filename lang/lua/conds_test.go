// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"reflect"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// Colour, AND and fire-length triggers in native Lua run on the engine's generic
// trigger.ColorCond, trigger.And and trigger.FireLength; wpmu.stats() counts the rules.
func TestColorAndMultiConditionTriggers(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  wpmu.trigger{color = {fg = 2}, fn = function(m)
	    local runs = {}
	    for i = 1, #m do runs[#runs + 1] = m[i] end
	    wpmu.send("green " .. m[0] .. " runs=" .. table.concat(runs, "|"))
	  end}
	  wpmu.trigger{match = "^You see", regex = true, all = {"^Exits: (\\w+)", {color = "fg:1"}}, delta = 2, fn = function(m)
	    wpmu.send("room " .. m.all[1][0] .. "|" .. m.all[2][1] .. "|" .. m.all[3][0])
	  end}
	  wpmu.trigger{match = "Inventory:*", lines = 2, fn = function(m)
	    wpmu.send((m.open and "open " or "inv ") .. m.text)
	  end}
	  local ok, err = pcall(wpmu.trigger, {color = {fg = "ignore"}, fn = function() end})
	  wpmu.var.set("bad", err)
	  local s = wpmu.stats()
	  wpmu.var.set("stats", s.triggers.total .. "," .. s.triggers.patterns.total)
	`)
	r.OnLine("w", proto.Line{Spans: []proto.Span{{S: "a "}, {S: "green", Fg: pc(2)}, {S: " and "}, {S: "more", Fg: pc(2)}}}, true)
	r.OnLine("w", line("You see a room"), true)
	r.OnLine("w", line("Exits: north"), true)
	r.OnLine("w", proto.Line{Spans: []proto.Span{{S: "a "}, {S: "red", Fg: pc(1)}, {S: " door"}}}, true)
	for _, l := range []string{"Inventory:", "a sword", "a shield", "a rock"} {
		r.OnLine("w", line(l), true)
	}
	var got []string
	for _, s := range h.sends {
		got = append(got, s.text)
	}
	want := []string{"green green runs=green|more", "room You see|north|red", "inv Inventory:", "open a sword", "open a shield"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sends\n got %q\nwant %q", got, want)
	}
	if v, _ := r.GetVar("bad"); !strings.Contains(v.(string), "ignore both") {
		t.Errorf("ignoring both colour sides should be refused: %v", v)
	}
	if v, _ := r.GetVar("stats"); v != "3,5" {
		t.Errorf("stats %v", v)
	}
}

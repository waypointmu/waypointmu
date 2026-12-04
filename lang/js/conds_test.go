// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/trigger"
)

// spanCursor is a line cursor with styled spans, as the clients' cursors are.
type spanCursor struct {
	cursor
	spans []proto.Span
}

func (c *spanCursor) Spans() []proto.Span { return c.spans }

func green() *proto.Color { c := proto.Palette(2); return &c }

func styled(spans ...proto.Span) *spanCursor {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.S)
	}
	return &spanCursor{cursor: cursor{text: b.String()}, spans: spans}
}

// Colour, AND and fire-length triggers in JS run on the engine's generic trigger.ColorCond,
// trigger.And and trigger.FireLength; wpmu.stats() counts the realm's definitions.
func TestColorAndMultiTriggers(t *testing.T) {
	reg := trigger.New(trigger.Options{})
	g := newRig(t, func(o *Options) { o.Triggers = reg })
	g.mustLoad("w", "conds", `export function start() {
  wpmu.triggers.add({ color: { fg: 2 }, fn: (m) => wpmu.events.raise("green", m.groups.join("|")) });
  wpmu.triggers.add({ pattern: "^You see", and: [{ pattern: "^Exits:" }], delta: 1,
    fn: (m) => wpmu.events.raise("room", m.all.map((g) => g[0]).join("|")) });
  wpmu.triggers.add({ pattern: "^Inventory:", fireLength: 2, fn: (m) => wpmu.events.raise("inv", m.open ? "open:" + m.line : m.line) });
  try { wpmu.triggers.add({ color: { fg: "ignore" }, fn: () => {} }); } catch (e) { wpmu.events.raise("bad", e.message); }
  const s = wpmu.stats();
  wpmu.events.raise("stats", s.triggers.total, s.triggers.patterns.total);
}`)
	line := func(c trigger.Cursor) { reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: c}) }
	line(styled(proto.Span{S: "plain "}, proto.Span{S: "green", Fg: green()}, proto.Span{S: " plain "}, proto.Span{S: "more", Fg: green()}))
	if r, ok := g.bus.find("green"); !ok || r.args[0] != "green|green|more" {
		t.Fatalf("colour trigger %v %v", r, ok)
	}
	line(&cursor{text: "You see a room"})
	line(&cursor{text: "Exits: north"})
	if r, ok := g.bus.find("room"); !ok || r.args[0] != "You see|Exits:" {
		t.Fatalf("AND trigger %v %v", r, ok)
	}
	for _, l := range []string{"Inventory:", "a sword", "a shield", "a rock"} {
		line(&cursor{text: l})
	}
	var inv []string
	for _, r := range g.bus.got {
		if r.name == "inv" {
			inv = append(inv, r.args[0].(string))
		}
	}
	if strings.Join(inv, ",") != "Inventory:,open:a sword,open:a shield" {
		t.Fatalf("fire length %v", inv)
	}
	if r, ok := g.bus.find("bad"); !ok || !strings.Contains(r.args[0].(string), "ignore both") {
		t.Fatalf("ignoring both sides should be refused: %v %v", r, ok)
	}
	if r, ok := g.bus.find("stats"); !ok || r.args[0].(float64) != 3 || r.args[1].(float64) != 4 {
		t.Fatalf("stats %v %v", r, ok)
	}
}

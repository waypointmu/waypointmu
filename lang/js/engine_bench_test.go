// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"fmt"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/trigger"
)

// BenchmarkLoadLCARS is a package's load through the real Realm path: a new vm, the prelude and cairn,
// then the package's parse, compile and start (the LCARS operations console of ui_api_test.go).
// Run with: go test -run x -bench . ./lang/js/
func BenchmarkLoadLCARS(b *testing.B) {
	u := newUIRig(b)
	u.mustLoad("fs", "ops", lcarsOps) // warm the bytecode cache and the process
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		u.mustLoad("fs", "ops", lcarsOps)
	}
}

// BenchmarkTriggerLine is a trigger-style call through the host path: a line reaches a package's
// trigger, whose callback reads the match, gags the line and raises an event (host calls both ways).
func BenchmarkTriggerLine(b *testing.B) {
	reg := trigger.New(trigger.Options{})
	g := newRig(b, func(o *Options) { o.Triggers = reg })
	g.mustLoad("w", "trig", `export function start() {
  wpmu.triggers.add({ pattern: "^You hit (?<who>\\w+) for (\\d+)", fn: (m) => { wpmu.line.gag(); wpmu.events.raise("hit", m.named.who, m.groups[2]); } });
}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := &cursor{text: "You hit orc for 12 damage"}
		reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: c})
		if !c.gagged {
			b.Fatal("trigger did not run")
		}
		g.bus.got = nil
	}
}

// BenchmarkHandler5Calls is a package handler that calls five wpmu.* functions per event (the
// boundary cost: each call crosses Go<->JS).
func BenchmarkHandler5Calls(b *testing.B) {
	reg := trigger.New(trigger.Options{})
	g := newRig(b, func(o *Options) { o.Triggers = reg })
	g.mustLoad("w", "h5", `export function start() {
  wpmu.triggers.add({ pattern: "^You hit", fn: (m) => {
    const t = wpmu.line.text(); wpmu.perm.has("lines"); wpmu.supports("gmcp"); wpmu.events.raise("hit", t, 3); wpmu.line.gag();
  } });
}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := &cursor{text: "You hit orc for 12 damage"}
		reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: c})
		if !c.gagged {
			b.Fatal("trigger did not run")
		}
		g.bus.got = nil
	}
}

// BenchmarkTriggers40Regex is a game line over 40 regex triggers of one package: one matches, the
// rest are the usual non-matching patterns of a busy package.
func BenchmarkTriggers40Regex(b *testing.B) {
	reg := trigger.New(trigger.Options{})
	g := newRig(b, func(o *Options) { o.Triggers = reg })
	var src strings.Builder
	src.WriteString("export function start() {\n")
	for i := 0; i < 39; i++ {
		switch i % 4 {
		case 0:
			fmt.Fprintf(&src, "  wpmu.triggers.add({ pattern: \"^Your (\\\\w+) misses the foe%d\", fn: () => {} });\n", i)
		case 1:
			fmt.Fprintf(&src, "  wpmu.triggers.add({ pattern: \"(\\\\d+) gold coins from corpse%d\", fn: () => {} });\n", i)
		case 2:
			fmt.Fprintf(&src, "  wpmu.triggers.add({ pattern: \"^(?<who>\\\\w+) tells you: item%d\", fn: () => {} });\n", i)
		default:
			fmt.Fprintf(&src, "  wpmu.triggers.add({ pattern: \"You are hungry%d|You are thirsty%d\", fn: () => {} });\n", i, i)
		}
	}
	src.WriteString("  wpmu.triggers.add({ pattern: \"^You hit (?<who>\\\\w+) for (\\\\d+)\", fn: (m) => { wpmu.line.gag(); } });\n}\n")
	g.mustLoad("w", "t40", src.String())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := &cursor{text: "You hit orc for 12 damage"}
		reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: c})
		if !c.gagged {
			b.Fatal("trigger did not run")
		}
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/trigger"
)

// BenchmarkLoadLCARS is a package's load through the real Realm path: a new vm, the prelude and cairn,
// then the package's parse, compile and start (the LCARS operations console of ui_api_test.go).
// Compare engines with: go test -run x -bench . ./lang/js/ [-tags wpmu_qjs_modernc]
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

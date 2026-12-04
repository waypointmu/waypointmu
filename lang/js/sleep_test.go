//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// await wpmu.sleep(ms) resolves on a loop timer: the package's other handlers run meanwhile, and
// the awaiting function goes on after ms with its state.
func TestSleep(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "sl", `export async function start() {
  wpmu.events.on("poke", () => wpmu.events.raise("poked"));
  const x = 41;
  await wpmu.sleep(200);
  wpmu.events.raise("woke", x + 1);
}`)
	g.loop.RunUntilIdle()
	g.rs.Raise("w", "poke")
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("poked"); !ok {
		t.Fatalf("the other handler did not run; logs %v", g.logs)
	}
	g.clk.Advance(150 * time.Millisecond)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("woke"); ok {
		t.Fatal("woke early")
	}
	g.clk.Advance(50 * time.Millisecond)
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("woke"); !ok || r.args[0].(float64) != 42 {
		t.Fatalf("woke %v %v; logs %v", r, ok, g.logs)
	}
}

// Pending sleeps count against script_max_waits_package.
func TestSleepCap(t *testing.T) {
	g := newRig(t, func(o *Options) {
		o.Limits = func(string) core.ScriptLimits { return core.ScriptLimits{MaxWaitsPackage: 2}.WithDefaults() }
	})
	g.mustLoad("w", "cap", `export function start() {
  for (let i = 0; i < 3; i++) wpmu.sleep(1000).then(() => {}, (e) => wpmu.events.raise("refused", e.message));
}`)
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("refused")
	if !ok || !strings.Contains(r.args[0].(string), "script_max_waits_package") {
		t.Fatalf("refused %v %v; logs %v", r, ok, g.logs)
	}
}

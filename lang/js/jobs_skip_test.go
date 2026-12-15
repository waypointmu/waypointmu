// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/trigger"
)

// jobsScenarios create promise rejections, microtasks and continuations inside a handler call; they
// are only observable when the engine's jobs are drained after the call.
var jobsScenarios = map[string]string{
	"unhandled-reject":  `Promise.reject(new Error("r1"));`,
	"reject-in-then":    `Promise.resolve().then(() => { throw new Error("in then"); });`,
	"microtask":         `queueMicrotask(() => wpmu.events.raise("mt", 1)); wpmu.events.raise("sync", 0);`,
	"microtask-throws":  `queueMicrotask(() => { throw new Error("mt boom"); }); queueMicrotask(() => wpmu.events.raise("after", 1));`,
	"await-continues":   `(async () => { await null; wpmu.events.raise("cont", 1); await Promise.resolve(); wpmu.events.raise("cont", 2); })();`,
	"await-throws":      `(async () => { await null; throw new Error("after await"); })();`,
	"async-chain":       `new Promise((res) => res(5)).then((v) => v + 1).then((v) => wpmu.events.raise("chain", v));`,
	"handled-reject":    `Promise.reject(new Error("h")).catch((e) => wpmu.events.raise("caught", e.message));`,
	"reject-late-catch": `const p = Promise.reject(new Error("late")); queueMicrotask(() => p.catch(() => wpmu.events.raise("late", 1)));`,
	"timer-and-micro":   `setTimeout(() => wpmu.events.raise("timer", 1), 5); queueMicrotask(() => wpmu.events.raise("mt", 1));`,
	"return-reject":     `return Promise.reject(new Error("ret"));`,
	"throw-sync":        `throw new Error("sync");`,
	"return-async":      `return (async () => { await null; throw new Error("ret async"); })();`,
	"nothing":           `wpmu.events.raise("plain", 1);`,
}

type jobsOutcome struct {
	logs   []string
	events []string
}

func runJobsScenario(t *testing.T, body string, skip bool) jobsOutcome {
	t.Helper()
	old := disableJobsSkip
	disableJobsSkip = !skip
	defer func() { disableJobsSkip = old }()
	g, reg := stdRig(t, "demo/jobs", `export function start(api) {
  api.on("command", "go", () => { `+body+` });
  api.on("command", "goasync", async () => { `+body+` });
  wpmu.triggers.add({ pattern: "^line", fn: () => { `+body+` } });
}`, "input", "lines")
	run := func() {
		g.loop.RunUntilIdle()
		g.clk.Advance(50 * time.Millisecond)
		g.loop.RunUntilIdle()
	}
	reg.AtSend("w", "w", "go")
	run()
	reg.AtSend("w", "w", "goasync")
	run()
	reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: &cursor{text: "line"}})
	run()
	var o jobsOutcome
	o.logs = append(o.logs, g.logs...)
	for _, e := range g.bus.got {
		o.events = append(o.events, fmt.Sprint(e.name, e.args))
	}
	return o
}

// A promise rejection, a microtask or an await continuation created inside a handler call is
// observed the same with the job-drain shortcut and without it.
func TestJobsSkipSameBehaviour(t *testing.T) {
	for name, body := range jobsScenarios {
		t.Run(name, func(t *testing.T) {
			with := runJobsScenario(t, body, true)
			without := runJobsScenario(t, body, false)
			if !reflect.DeepEqual(with, without) {
				t.Errorf("with skip:\n  logs %q\n  events %q\nwithout skip:\n  logs %q\n  events %q", with.logs, with.events, without.logs, without.events)
			}
			t.Logf("logs %q events %q", without.logs, without.events)
		})
	}
}

// A runaway microtask loop created inside a handler is stopped by the watchdog the same way with
// the shortcut and without it, and counts as a breach.
func TestJobsSkipRunawayMicrotaskUnderWatchdog(t *testing.T) {
	for _, skip := range []bool{true, false} {
		t.Run(fmt.Sprintf("skip=%v", skip), func(t *testing.T) {
			old := disableJobsSkip
			disableJobsSkip = !skip
			defer func() { disableJobsSkip = old }()
			g := newRig(t, func(o *Options) {
				o.Limits = func(string) core.ScriptLimits {
					return core.ScriptLimits{Deadline: core.Duration(100 * time.Millisecond), BreachMax: 3}
				}
			})
			g.loop.Close()
			g.loop = core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
			g.rs.o.Loop = g.loop
			r := g.mustLoad("w", "spin", `export function start() {} globalThis.spin = () => { const l = () => queueMicrotask(l); l(); };
globalThis.spinp = () => { const l = () => Promise.resolve().then(l); l(); };
globalThis.spina = () => { (async () => { for (;;) { await null; } })(); };`)
			for _, fn := range []string{"spin", "spinp", "spina"} {
				fn := fn
				t0 := time.Now()
				err := r.call(callHandler, fn, func() error { _, err := r.vm.Call(fn); return err })
				if !errors.Is(err, ErrInterrupted) {
					t.Fatalf("%s: %v, want ErrInterrupted", fn, err)
				}
				if d := time.Since(t0); d > 3*time.Second {
					t.Fatalf("%s stopped after %v", fn, d)
				}
			}
			if !r.Disabled() {
				t.Error("three hard breaches did not disable the package")
			}
		})
	}
}

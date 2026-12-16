// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js && wasm && !wpmu_nojs

package js

import (
	"errors"
	"syscall/js"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

// realRig is a rig on the real clock, whose watchdog timers are the real ones too.
func realRig(t *testing.T, hard time.Duration) *rig {
	g := newRig(t, func(o *Options) {
		o.Limits = func(string) core.ScriptLimits {
			return core.ScriptLimits{Deadline: core.Duration(hard), SoftDeadline: core.Duration(hard / 2), BreachMax: 3}
		}
	})
	g.loop.Close()
	g.loop = core.NewLoop(core.LoopOptions{Clock: core.RealClock{}, Workers: core.InlineWorkers})
	g.rs.o.Loop = g.loop
	return g
}

// The page's thread is taken away in the middle of a call.
func TestWasmFrozenPageIsNotScriptTime(t *testing.T) {
	g := realRig(t, time.Second)
	r := g.mustLoad("w", "small", `export function start() {} globalThis.small = () => { let n = 0; for (let i = 0; i < 600000; i++) n += i; return n; };`)
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		err := r.call(callHandler, "small", func() error {
			// yield to the event loop, which is then blocked for 2.5 s
			ch := make(chan struct{})
			var f js.Func
			f = js.FuncOf(func(js.Value, []js.Value) any {
				for t1 := time.Now(); time.Since(t1) < 2500*time.Millisecond; {
				}
				f.Release()
				close(ch)
				return nil
			})
			js.Global().Call("setTimeout", f, 0)
			<-ch
			_, err := r.vm.Call("small")
			return err
		})
		t.Logf("call took %v, err %v", time.Since(t0), err)
		if err != nil {
			t.Errorf("call %d: %v", i, err)
		}
	}
}

// A real runaway is still stopped at about its hard limit of running time, three of them disable the package.
func TestWasmRunawayStillBreaches(t *testing.T) {
	g := realRig(t, 300*time.Millisecond)
	r := g.mustLoad("w", "spin", `export function start() {} globalThis.spin = () => { for (;;) {} };`)
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		err := r.call(callHandler, "spin", func() error { _, err := r.vm.Call("spin"); return err })
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("call %d: %v, want ErrInterrupted", i, err)
		}
		if d := time.Since(t0); d < 250*time.Millisecond || d > 3*time.Second {
			t.Fatalf("call %d stopped after %v, want about 300ms", i, d)
		}
	}
	if !r.Disabled() {
		t.Fatal("three hard breaches did not disable the package")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && !js

package js

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

func stallRig(t *testing.T, hard time.Duration) (*rig, *Realm) {
	g := newRig(t, func(o *Options) {
		o.Limits = func(string) core.ScriptLimits {
			return core.ScriptLimits{Deadline: core.Duration(hard), SoftDeadline: core.Duration(hard / 2), BreachMax: 3}
		}
	})
	g.loop.Close()
	g.loop = core.NewLoop(core.LoopOptions{Clock: core.RealClock{}, Workers: core.InlineWorkers}) // real timers
	g.rs.o.Loop = g.loop
	r := g.mustLoad("w", "stall", `export function start() {}
globalThis.quick = () => { let n = 0; for (let i = 0; i < 1000; i++) n += i; stall(Number(globalThis.ms)); return n; };`)
	if err := r.vm.Host("stall", func(args []any) (any, error) {
		time.Sleep(time.Duration(args[0].(float64)) * time.Millisecond)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	return g, r
}

func callQuick(r *Realm, ms int) error {
	return r.call(callHandler, "quick", func() error {
		if err := r.vm.Eval("globalThis.ms = " + strconv.Itoa(ms)); err != nil {
			return err
		}
		_, err := r.vm.Call("quick")
		return err
	})
}

// A short handler whose wall-clock time was stretched past the hard limit by a stall outside the
// script (the process descheduled, a host function waiting on a loaded machine) is not killed: the
// limit counts time the script ran. Before, the watchdog's wall-clock timer interrupted it
// ("call interrupted at its hard limit") and counted a breach.
func TestNativeStallDoesNotBreachHardLimit(t *testing.T) {
	_, r := stallRig(t, 200*time.Millisecond)
	for i := 0; i < 5; i++ { // more than BreachMax: none may count
		if err := callQuick(r, 450); err != nil {
			t.Fatalf("call %d killed by a stall: %v", i, err)
		}
	}
	if r.Disabled() {
		t.Fatal("stalls disabled the package")
	}
}

// A call blocked far longer than the limit (a multiple of it) is still stopped by the wall-clock backstop.
func TestNativeBackstopStopsBlockedCall(t *testing.T) {
	_, r := stallRig(t, 100*time.Millisecond)
	err := callQuick(r, 1500)
	if !errors.Is(err, ErrInterrupted) {
		t.Fatalf("a call blocked for 15x the limit: %v, want ErrInterrupted", err)
	}
}

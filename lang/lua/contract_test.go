// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/abi/abitest"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
)

// The contract scenarios of package abi (abi/testdata/contracts/*.json) that name both engines: each
// case runs once in a JS realm and once in a Lua runtime, and both must give what the scenario says.
// Cases for client-level (JS only) calls run in lang/js (contract_test.go there).

type jsContractEngine struct {
	t     *testing.T
	clk   *core.FakeClock
	loop  *core.Loop
	realm *js.Realm
	out   []string
}

func (e *jsContractEngine) Exec(chunk string) error {
	err := e.realm.Eval(chunk)
	e.loop.RunUntilIdle()
	return err
}
func (e *jsContractEngine) Output() []string { return e.out }
func (e *jsContractEngine) Host(op string, ms int, text string, data map[string]any) error {
	switch op {
	case "advance":
		e.clk.Advance(time.Duration(ms) * time.Millisecond)
		e.loop.RunUntilIdle()
	case "settle":
		e.loop.RunUntilIdle()
	default:
		e.t.Fatalf("js rig: unknown host operation %q", op)
	}
	return nil
}

func newJSContract(t *testing.T, c abi.Case) abitest.Engine {
	e := &jsContractEngine{t: t}
	e.clk = core.NewFakeClock(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	e.loop = core.NewLoop(core.LoopOptions{Clock: e.clk, Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = e.loop.Close() })
	o := js.Options{Loop: e.loop, Front: "gui", Log: func(level, pkg, text string) { e.out = append(e.out, text) },
		Echo: func(world, text string) { e.out = append(e.out, "@cb host:echo "+jsonList(text)) },
		Send: func(world, text string) error { e.out = append(e.out, "@cb host:send "+jsonList(text)); return nil }}
	rs, err := js.New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.Close)
	var lerr error
	rs.World("w").Load(perm.Principal{Kind: perm.WorldPkg, ID: "contract"},
		js.Package{Files: map[string]string{"main.js": "export function start() {}"}, Entry: "main.js"},
		func(r *js.Realm, err error) { e.realm, lerr = r, err })
	e.loop.RunUntilIdle()
	if lerr != nil || e.realm == nil {
		t.Fatalf("load: %v", lerr)
	}
	return e
}

type luaContractEngine struct {
	t                  *testing.T
	r                  *Runtime
	h                  *fakeHost
	out                []string
	nlog, necho, nsend int
}

// jsonList is a one-argument callback record: ["text"].
func jsonList(s string) string { b, _ := json.Marshal([]string{s}); return string(b) }

func (e *luaContractEngine) Exec(chunk string) error { return e.r.Exec("w", chunk) }
func (e *luaContractEngine) Output() []string {
	for ; e.nlog < len(e.h.logs); e.nlog++ {
		e.out = append(e.out, e.h.logs[e.nlog].text)
	}
	for ; e.necho < len(e.h.echoes); e.necho++ {
		var b strings.Builder
		for _, sp := range e.h.echoes[e.necho] {
			b.WriteString(sp.S)
		}
		e.out = append(e.out, "@cb host:echo "+jsonList(b.String()))
	}
	for ; e.nsend < len(e.h.sends); e.nsend++ {
		e.out = append(e.out, "@cb host:send "+jsonList(e.h.sends[e.nsend].text))
	}
	return e.out
}
func (e *luaContractEngine) Host(op string, ms int, text string, data map[string]any) error {
	switch op {
	case "advance":
		e.h.advance(time.Duration(ms) * time.Millisecond)
	case "settle":
	default:
		e.t.Fatalf("lua rig: unknown host operation %q", op)
	}
	return nil
}

func newLuaContract(t *testing.T, c abi.Case) abitest.Engine {
	r, h := newRT(t, Options{Front: "gui"})
	return &luaContractEngine{t: t, r: r, h: h}
}

func TestContractScenariosJS(t *testing.T)  { abitest.RunAll(t, "js", newJSContract) }
func TestContractScenariosLua(t *testing.T) { abitest.RunAll(t, "lua", newLuaContract) }

var _ = strings.TrimSpace

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"encoding/json"
	glua "github.com/waypointmu/gopher-lua"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/abi/abitest"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// The contract scenarios of package abi (abi/testdata/contracts/*.json) that name both engines: each
// case runs once in a JS realm and once in a Lua runtime, and both must give what the scenario says.
// Cases for client-level (JS only) calls run in lang/js (contract_test.go there).
//
// A case asks for what the fake hosts must provide with rig tags ("wm", "menus", ...): the JS and
// the Lua side each have a registry of tags below (contract_rigs_test.go has the bigger ones).

// jsRig is the state a JS tag can set before the runtime is built.
type jsRig struct {
	owner perm.Principal // who the script is (default: a world package "contract")
	t     *testing.T
	opts  *js.Options
	e     *jsContractEngine
	post  []func()
	// hostOps are the rig-specific host operations ("line", ...).
	hostOps map[string]func(ms int, text string, data map[string]any) error
}

type luaRig struct {
	bind    func(e *luaContractEngine) // a tag that needs the engine (to record host calls) gets it here
	menus   *wm.Menus
	owner   string // the script's owner name ("pkg:mapper"); "" runs in the console, the player's own script
	vars    map[string]string
	settle  func() // waits for work off the loop (a request) to finish
	t       *testing.T
	opts    *Options
	h       *fakeHost
	r       *Runtime
	host    Host // the host the runtime is built with (a tag may wrap fakeHost)
	post    []func()
	hostOps map[string]func(ms int, text string, data map[string]any) error
}

var (
	jsRigs  = map[string]func(g *jsRig){"player": func(*jsRig) {}} // "player": the script is the player's own (JS: perm.User; Lua's console always is)
	luaRigs = map[string]func(g *luaRig){"player": func(*luaRig) {}}
)

type jsContractEngine struct {
	menus   *wm.Menus
	vars    map[string]string
	t       *testing.T
	clk     *core.FakeClock
	loop    *core.Loop
	realm   *js.Realm
	out     []string
	hostOps map[string]func(ms int, text string, data map[string]any) error
}

func (e *jsContractEngine) Exec(chunk string) error {
	err := e.realm.Eval(chunk)
	e.loop.RunUntilIdle()
	return err
}
func (e *jsContractEngine) Output() []string       { return e.out }
func (e *jsContractEngine) Var(name string) string { return e.vars[name] }
func (e *jsContractEngine) Host(op string, ms int, text string, data map[string]any) error {
	switch op {
	case "advance":
		e.clk.Advance(time.Duration(ms) * time.Millisecond)
		e.loop.RunUntilIdle()
	case "settle":
		e.loop.RunUntilIdle()
	default:
		f := e.hostOps[op]
		if f == nil {
			e.t.Fatalf("js rig: unknown host operation %q", op)
		}
		err := f(ms, text, data)
		e.loop.RunUntilIdle()
		return err
	}
	return nil
}

// record writes a callback record the scenarios read with "calls".
func (e *jsContractEngine) record(name string, args ...any) {
	b, _ := json.Marshal(args)
	e.out = append(e.out, "@cb "+name+" "+string(b))
}

func newJSContract(t *testing.T, c abi.Case) abitest.Engine {
	e := &jsContractEngine{t: t, vars: map[string]string{}, hostOps: map[string]func(int, string, map[string]any) error{}}
	e.clk = core.NewFakeClock(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	e.loop = core.NewLoop(core.LoopOptions{Clock: e.clk, Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = e.loop.Close() })
	reg := trigger.New(trigger.Options{})
	o := js.Options{Loop: e.loop, Front: "gui", Triggers: reg, Log: func(level, pkg, text string) { e.out = append(e.out, text) },
		Echo: func(world, text string) { e.record("host:echo", text) },
		Send: func(world, text string) error { e.record("host:send", text); return nil }}
	g := &jsRig{t: t, opts: &o, e: e, hostOps: e.hostOps, owner: perm.Principal{Kind: perm.WorldPkg, ID: "contract"}}
	e.hostOps["line"] = func(_ int, text string, _ map[string]any) error {
		cur := &trigCursor{text: text}
		reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: cur})
		e.record("host:line", map[string]any{"text": cur.text, "gagged": cur.gagged})
		return nil
	}
	e.hostOps["input"] = func(_ int, text string, _ map[string]any) error {
		out, handled := reg.AtSend("w", "w", text)
		e.record("host:input", map[string]any{"text": out, "handled": handled})
		return nil
	}
	for _, tag := range c.Rig {
		f := jsRigs[tag]
		if f == nil {
			t.Fatalf("js rig: unknown tag %q", tag)
		}
		f(g)
	}
	rs, err := js.New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.Close)
	var lerr error
	if c.HasRig("player") {
		g.owner = perm.Principal{Kind: perm.User, ID: "contract"}
	}
	rs.World("w").Load(g.owner,
		js.Package{Files: map[string]string{"main.js": "export function start() {}"}, Entry: "main.js"},
		func(r *js.Realm, err error) { e.realm, lerr = r, err })
	e.loop.RunUntilIdle()
	if lerr != nil || e.realm == nil {
		t.Fatalf("load: %v", lerr)
	}
	for _, f := range g.post {
		f()
	}
	return e
}

type trigCursor struct {
	text   string
	gagged bool
}

func (c *trigCursor) Text() string        { return c.text }
func (c *trigCursor) Gag()                { c.gagged = true }
func (c *trigCursor) Gagged() bool        { return c.gagged }
func (c *trigCursor) Replace(text string) { c.text = text }

type luaContractEngine struct {
	owner              string
	env                *glua.LTable
	vars               map[string]string
	settle             func()
	t                  *testing.T
	r                  *Runtime
	h                  *fakeHost
	out                []string
	nlog, necho, nsend int
	hostOps            map[string]func(ms int, text string, data map[string]any) error
}

// jsonList is a one-argument callback record: ["text"].
func jsonList(s string) string { b, _ := json.Marshal([]string{s}); return string(b) }

func (e *luaContractEngine) record(name string, args ...any) {
	b, _ := json.Marshal(args)
	e.out = append(e.out, "@cb "+name+" "+string(b))
}

func (e *luaContractEngine) Var(name string) string { return e.vars[name] }
func (e *luaContractEngine) Exec(chunk string) error {
	if e.owner == "" {
		return e.r.Exec("w", chunk)
	}
	if e.env == nil {
		e.env = e.r.NewEnv(e.owner)
	}
	return e.r.Run(e.env, e.owner, "contract", chunk)
}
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
		if e.settle != nil {
			e.settle()
		}
		e.h.advance(0) // a resumed script is scheduled on the host's clock
	default:
		f := e.hostOps[op]
		if f == nil {
			e.t.Fatalf("lua rig: unknown host operation %q", op)
		}
		return f(ms, text, data)
	}
	return nil
}

func newLuaContract(t *testing.T, c abi.Case) abitest.Engine {
	opts := Options{Front: "gui"}
	h := newFakeHost()
	g := &luaRig{vars: map[string]string{}, t: t, opts: &opts, h: h, host: h, hostOps: map[string]func(int, string, map[string]any) error{}}
	for _, tag := range c.Rig {
		f := luaRigs[tag]
		if f == nil {
			t.Fatalf("lua rig: unknown tag %q", tag)
		}
		f(g)
	}
	if opts.Clock == nil {
		opts.Clock = h
	}
	r := New(g.host, opts)
	h.rt = r
	g.r = r
	t.Cleanup(r.Close)
	e := &luaContractEngine{owner: g.owner, t: t, r: r, h: h, hostOps: g.hostOps, vars: g.vars, settle: g.settle}
	g.hostOps["line"] = func(_ int, text string, _ map[string]any) error {
		res := r.OnLine("w", line(text), true)
		var b strings.Builder
		for _, sp := range res.Spans {
			b.WriteString(sp.S)
		}
		e.out = append(e.out, "@cb host:line "+mustJSON([]any{map[string]any{"text": b.String(), "gagged": res.Gag}}))
		return nil
	}
	g.hostOps["input"] = func(_ int, text string, _ map[string]any) error {
		handled := r.OnInput("w", text)
		e.out = append(e.out, "@cb host:input "+mustJSON([]any{map[string]any{"handled": handled}}))
		return nil
	}
	if g.bind != nil {
		g.bind(e)
	}
	for _, f := range g.post {
		f()
	}
	return e
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestContractScenariosJS(t *testing.T)  { abitest.RunAll(t, "js", newJSContract, notClientCase) }
func TestContractScenariosLua(t *testing.T) { abitest.RunAll(t, "lua", newLuaContract, notClientCase) }

// notClientCase: cases that need a client-level extension run in lang/js (contract_test.go there).
func notClientCase(c abi.Case) bool {
	for _, r := range c.Rig {
		if strings.HasPrefix(r, "client") {
			return false
		}
	}
	return true
}

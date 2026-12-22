// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/vfs"
)

type raised struct {
	name string
	args []any
}

// testBus records raises and delivers to subscribers.
type testBus struct {
	*abi.LocalBus
	got []raised
}

func (b *testBus) Raise(session, name string, args ...any) {
	b.got = append(b.got, raised{name, args})
	b.LocalBus.Raise(session, name, args...)
}

func (b *testBus) find(name string) (raised, bool) {
	for _, r := range b.got {
		if r.name == name {
			return r, true
		}
	}
	return raised{}, false
}

type rig struct {
	t    testing.TB
	loop *core.Loop
	clk  *core.FakeClock
	bus  *testBus
	rs   *Runtimes
	logs []string
}

func newRig(t testing.TB, mod func(*Options)) *rig {
	t.Helper()
	clk := core.NewFakeClock(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	g := &rig{t: t, clk: clk, bus: &testBus{LocalBus: abi.NewLocalBus()}}
	g.loop = core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
	o := Options{Loop: g.loop, Events: g.bus, Log: func(level, pkg, text string) {
		g.logs = append(g.logs, level+" "+pkg+": "+text)
	}}
	if mod != nil {
		mod(&o)
	}
	rs, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	g.rs = rs
	t.Cleanup(func() { rs.Close(); g.loop.Close() })
	return g
}

func pkgOf(id string) perm.Principal { return perm.Principal{Kind: perm.WorldPkg, ID: id} }

func (g *rig) load(world, id string, files map[string]string) (*Realm, error) {
	g.t.Helper()
	var realm *Realm
	var lerr error
	done := false
	g.rs.World(world).Load(pkgOf(id), Package{Files: files, Entry: "main.js"}, func(r *Realm, err error) {
		realm, lerr, done = r, err, true
	})
	g.loop.RunUntilIdle()
	if !done {
		g.t.Fatal("load did not finish")
	}
	return realm, lerr
}

func (g *rig) mustLoad(world, id, src string) *Realm {
	g.t.Helper()
	r, err := g.load(world, id, map[string]string{"main.js": src})
	if err != nil {
		g.t.Fatal(err)
	}
	return r
}

func TestStartAndRuntimePerWorldAndRealmIsolation(t *testing.T) {
	g := newRig(t, nil)
	src := `globalThis.mine = (globalThis.mine || 0) + 1;
export function start(ctx) { wpmu.events.raise("started", ctx.world, ctx.pkg.id, globalThis.mine); }`
	g.mustLoad("nexus", "a", src)
	g.mustLoad("nexus", "b", src)
	g.mustLoad("other", "a", src)
	var n int
	for _, r := range g.bus.got {
		if r.name != "started" {
			continue
		}
		n++
		if r.args[2].(float64) != 1 {
			t.Fatalf("realm saw another realm's global: %v", r.args)
		}
	}
	if n != 3 {
		t.Fatalf("started %d times, want 3", n)
	}
	if _, ok := g.rs.World("nexus").Realm("b"); !ok {
		t.Fatal("realm b missing")
	}
}

func TestMemoryLimitIsExact(t *testing.T) {
	g := newRig(t, func(o *Options) {
		o.Limits = func(string) core.ScriptLimits { return core.ScriptLimits{Memory: 4 << 20} }
	})
	r := g.mustLoad("w", "m", `export function start() {}
globalThis.grow = (mb) => { const a = []; for (let i = 0; i < mb; i++) a.push("x".repeat(1 << 20)); return a.length; };`)
	cb := func(mb int) error {
		return r.call(callHandler, "grow", func() error { _, err := r.vm.Call("grow", mb); return err })
	}
	if err := cb(1); err != nil {
		t.Fatalf("1 MiB under a 4 MiB limit failed: %v", err)
	}
	err := cb(16)
	if err == nil || !strings.Contains(err.Error(), "out of memory") {
		t.Fatalf("16 MiB under a 4 MiB limit: %v", err)
	}
}

func TestWatchdogInterruptsAndBreachesDisable(t *testing.T) {
	g := newRig(t, func(o *Options) {
		o.Limits = func(string) core.ScriptLimits {
			return core.ScriptLimits{Deadline: core.Duration(50 * time.Millisecond), BreachMax: 3}
		}
	})
	// A real-clock loop: the watchdog must stop a busy loop while the loop goroutine is stuck in it.
	g.loop.Close()
	g.loop = core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	g.rs.o.Loop = g.loop
	r := g.mustLoad("w", "spin", `export function start() {} globalThis.spin = () => { for (;;) {} };`)
	for i := 0; i < 3; i++ {
		err := r.call(callHandler, "spin", func() error { _, err := r.vm.Call("spin"); return err })
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("call %d: %v, want ErrInterrupted", i, err)
		}
	}
	if !r.Disabled() {
		t.Fatal("three hard breaches did not disable the package")
	}
	if err := r.call(callHandler, "again", func() error { return nil }); !errors.Is(err, ErrDisabled) {
		t.Fatalf("call after disable: %v", err)
	}
}

func TestModulesResolveOnlyInsideThePackage(t *testing.T) {
	g := newRig(t, nil)
	_, err := g.load("w", "mods", map[string]string{
		"main.js":       `import { twice } from "./lib/math.js"; export function start() { wpmu.events.raise("v", twice(21)); }`,
		"lib/math.js":   `import { one } from "../lib/one.js"; export const twice = (n) => n * 2 * one;`,
		"lib/one.js":    `export const one = 1;`,
		"lib/unused.js": `export const x = 0;`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := g.bus.find("v"); !ok || v.args[0].(float64) != 42 {
		t.Fatalf("import chain result %v %v", v, ok)
	}
	for _, bad := range []string{`import x from "fs";`, `import x from "../outside.js";`, `import x from "./missing.js";`} {
		_, err := g.load("w", "bad", map[string]string{"main.js": bad + " export function start() {}"})
		if err == nil {
			t.Fatalf("%s loaded", bad)
		}
	}
}

func TestReadPackageFromFS(t *testing.T) {
	fsys := fstest.MapFS{
		"main.js":    {Data: []byte(`export function start() {}`)},
		"readme.txt": {Data: []byte(`ignored`)},
	}
	p, err := ReadPackage(fsys, "main.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 1 {
		t.Fatalf("files %v", p.Files)
	}
	if _, err := ReadPackage(fsys, "nope.js"); err == nil {
		t.Fatal("missing entry accepted")
	}
}

func TestPromisesForStoreFilesOnWorkers(t *testing.T) {
	dir := t.TempDir()
	kv, err := store.OpenKV(filepath.Join(dir, "kv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := vfs.NewDir(filepath.Join(dir, "files"), vfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	g := newRig(t, func(o *Options) {
		o.Storage = func(perm.Principal) (Storage, error) { return Storage{KV: kv, FS: f}, nil }
	})
	g.mustLoad("w", "store", `export async function start() {
  await wpmu.store.kv.set("hp", {cur: 7});
  const v = await wpmu.store.kv.get("hp");
  await wpmu.fs.write("note.txt", "hello");
  const t = await wpmu.fs.read("note.txt");
  const ls = await wpmu.fs.list(".");
  let missing = "none";
  try { await wpmu.fs.read("nope.txt"); } catch (e) { missing = e.name; }
  wpmu.events.raise("done", v.cur, t, ls, missing);
}`)
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("done")
	if !ok {
		t.Fatalf("promises never settled; logs %v", g.logs)
	}
	if r.args[0].(float64) != 7 || r.args[1] != "hello" || r.args[3] != "Error" {
		t.Fatalf("results %v", r.args)
	}
}

func TestTimersAndSetTimeout(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "tm", `export function start() {
  let n = 0;
  const h = setInterval(() => { n++; if (n === 3) { clearInterval(h); wpmu.events.raise("ticks", n); } }, 100);
  setTimeout(() => wpmu.events.raise("once"), 50);
}`)
	for i := 0; i < 10; i++ {
		g.clk.Advance(100 * time.Millisecond)
		g.loop.RunUntilIdle()
	}
	if _, ok := g.bus.find("once"); !ok {
		t.Fatalf("setTimeout never fired; logs %v", g.logs)
	}
	if r, ok := g.bus.find("ticks"); !ok || r.args[0].(float64) != 3 {
		t.Fatalf("interval: %v %v", r, ok)
	}
}

type cursor struct {
	text   string
	gagged bool
}

func (c *cursor) Text() string        { return c.text }
func (c *cursor) Gag()                { c.gagged = true }
func (c *cursor) Gagged() bool        { return c.gagged }
func (c *cursor) Replace(text string) { c.text = text }

func TestTriggersAndAliases(t *testing.T) {
	reg := trigger.New(trigger.Options{})
	g := newRig(t, func(o *Options) { o.Triggers = reg })
	g.mustLoad("w", "trig", `export function start() {
  wpmu.triggers.add({ pattern: "^You hit (?<who>\\w+) for (\\d+)", fn: (m) => { wpmu.line.gag(); wpmu.events.raise("hit", m.named.who, m.groups[2]); } });
  wpmu.triggers.add({ kind: "alias", style: "begin", pattern: "kk ", fn: (m) => "kill " + m.line.slice(3) });
}`)
	c := &cursor{text: "You hit orc for 12 damage"}
	reg.DispatchLine(&trigger.Context{Session: "w", World: "w", Cursor: c})
	if !c.gagged {
		t.Fatal("trigger did not gag")
	}
	if r, ok := g.bus.find("hit"); !ok || r.args[0] != "orc" || r.args[1] != "12" {
		t.Fatalf("hit %v %v", r, ok)
	}
	out, _ := reg.AtSend("w", "w", "kk orc")
	if out != "kill orc" {
		t.Fatalf("alias produced %q", out)
	}
}

type sink struct{ rs *Runtimes }

func (s *sink) Callback(owner ui.Owner, e ui.Event) { s.rs.HandleUIEvent("w", owner, e) }

func TestRawUIMountBindCallback(t *testing.T) {
	sk := &sink{}
	trees := ui.NewTrees(ui.Options{Events: sk})
	g := newRig(t, func(o *Options) { o.UI = trees })
	sk.rs = g.rs
	g.mustLoad("w", "ui", `export function start() {
  const cb = wpmu.ui._raw.callback((e) => wpmu.events.raise("clicked", e.node));
  const t = wpmu.ui._raw.mount({ kind: "panel" }, { id: "root", widget: "col", children: [
    { id: "hp", widget: "gauge", props: { value: 0, max: 100 } },
    { id: "go", widget: "button", props: { text: "Go" }, on: { click: { callback: cb } } } ] });
  wpmu.ui._raw.bind(t, "hp", "value", "@vitals.hp");
  wpmu.ui._raw.setData("vitals", { hp: 40 });
  wpmu.events.raise("tree", t);
}`)
	r, ok := g.bus.find("tree")
	if !ok {
		t.Fatalf("mount failed: %v", g.logs)
	}
	tree := r.args[0].(string)
	ts, _ := trees.Snapshot("w").Tree(tree)
	if ts.Root == nil {
		t.Fatal("tree not in snapshot")
	}
	if err := trees.Emit(tree, "go", "click", nil); err != nil {
		t.Fatal(err)
	}
	if r, ok := g.bus.find("clicked"); !ok || r.args[0] != "go" {
		t.Fatalf("callback %v %v", r, ok)
	}
}

func TestStubsThrowClearly(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "stub", `export function start() {
  try { wpmu.pkg.info("x"); } catch (e) { wpmu.events.raise("err", e.message); }
}`)
	if r, ok := g.bus.find("err"); !ok || !strings.Contains(r.args[0].(string), "not implemented yet") {
		t.Fatalf("%v %v", r, ok)
	}
}

func TestLoadUsesTheBytecodeCache(t *testing.T) {
	c := NewCache(t.TempDir(), nil)
	g := newRig(t, func(o *Options) { o.Cache = c })
	src := `export function start() { wpmu.events.raise("ran"); }`
	g.mustLoad("w", "c", src)
	key := SourceHash(src + entryTail)
	if !g.rs.eng.bytecode() {
		// an engine with no bytecode (go-quickjs) skips the cache without a warning
		if _, ok := c.Get(key); ok {
			t.Fatal("cache filled by an engine with no bytecode")
		}
		g.mustLoad("w", "c", src)
		return
	}
	if _, ok := c.Get(key); !ok {
		t.Fatal("first load did not fill the cache")
	}
	g.bus.got = nil
	g.mustLoad("w", "c", src) // from the cache
	if _, ok := g.bus.find("ran"); !ok {
		t.Fatal("cached bytecode did not run")
	}
}

func TestRealmEval(t *testing.T) {
	g := newRig(t, nil)
	var realm *Realm
	g.rs.World("w").Load(perm.Principal{Kind: perm.User, ID: "console", World: "w"}, Package{Files: map[string]string{"c.js": "export function start() {}"}, Entry: "c.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		realm = r
	})
	g.loop.RunUntilIdle()
	if realm == nil {
		t.Fatal("no realm")
	}
	if err := realm.Eval("globalThis.x = 40 + 2; wpmu.log.info('x=' + x)"); err != nil {
		t.Fatal(err)
	}
	if err := realm.Eval("globalThis.x.y.z = 1"); err == nil {
		t.Fatal("a TypeError was not reported")
	}
}

func TestTFEval(t *testing.T) {
	var got []string
	g := newRig(t, func(o *Options) {
		o.TF = func(world, code string) error { got = append(got, world+": "+code); return nil }
	})
	load := func(kind perm.Kind) *Realm {
		var realm *Realm
		g.rs.World("w").Load(perm.Principal{Kind: kind, ID: "p", World: "w"}, Package{Files: map[string]string{"p.js": "export function start() {}"}, Entry: "p.js"}, func(r *Realm, err error) {
			if err != nil {
				t.Fatal(err)
			}
			realm = r
		})
		g.loop.RunUntilIdle()
		return realm
	}
	if err := load(perm.User).Eval("wpmu.tf.eval('/echo hi')"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "w: /echo hi" {
		t.Fatalf("got %v", got)
	}
	if err := load(perm.WorldPkg).Eval("wpmu.tf.eval('/echo no')"); err == nil {
		t.Fatal("a world package ran TF")
	}
}

// noTimerClock is a clock whose AfterFunc timers never fire: single-threaded js/wasm, where the
// watchdog's timer goroutine cannot run while a script spins.
type noTimerClock struct{ core.Clock }

type deadTimer struct{}

func (deadTimer) Stop() bool                                    { return true }
func (deadTimer) C() <-chan time.Time                           { return nil }
func (noTimerClock) AfterFunc(time.Duration, func()) core.Timer { return deadTimer{} }

func TestPolledDeadlineStopsRunawayWithoutTimers(t *testing.T) {
	old := pollDeadline
	pollDeadline = true
	defer func() { pollDeadline = old }()
	g := newRig(t, func(o *Options) {
		o.Limits = func(string) core.ScriptLimits {
			return core.ScriptLimits{Deadline: core.Duration(100 * time.Millisecond), BreachMax: 3}
		}
	})
	g.loop.Close()
	g.loop = core.NewLoop(core.LoopOptions{Clock: noTimerClock{core.RealClock{}}, Workers: core.InlineWorkers})
	g.rs.o.Loop = g.loop
	r := g.mustLoad("w", "spin", `export function start() {} globalThis.spin = () => { for (;;) {} };`)
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		err := r.call(callHandler, "spin", func() error { _, err := r.vm.Call("spin"); return err })
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("call %d: %v, want ErrInterrupted", i, err)
		}
		if d := time.Since(t0); d < 90*time.Millisecond || d > 2*time.Second {
			t.Fatalf("call %d stopped after %v, want about 100ms", i, d)
		}
	}
	if !r.Disabled() {
		t.Fatal("three polled hard breaches did not disable the package")
	}
}

func TestGqVMDeadlineHookFakeClock(t *testing.T) {
	old := pollDeadline
	pollDeadline = true
	defer func() { pollDeadline = old }()
	v, err := gqEngine{}.newVM()
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	dv := v.(deadlineVM)
	dv.SetDeadline(now.Add(time.Second), func() time.Time { now = now.Add(time.Millisecond); return now })
	if err := v.Eval(`globalThis.f = () => { for (;;) {} }`); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call("f"); err == nil {
		t.Fatal("runaway was not stopped")
	}
	if !dv.EndDeadline() {
		t.Fatal("deadline hit not reported")
	}
	if dv.EndDeadline() {
		t.Fatal("hit reported twice")
	}
}

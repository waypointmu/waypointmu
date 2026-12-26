//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/trigger"
)

// stdRig loads a package of the standard (api.on, commands) into world "w" with the permissions
// allowed names.
func stdRig(t *testing.T, id, src string, allowed ...string) (*rig, *trigger.Registry) {
	t.Helper()
	reg := trigger.New(trigger.Options{})
	g := newRig(t, func(o *Options) { o.Triggers = reg })
	ok := func(p string) bool {
		for _, a := range allowed {
			if a == p {
				return true
			}
		}
		return false
	}
	var lerr error
	g.rs.World("w").Load(pkgOf(id), Package{Files: map[string]string{"main.js": src}, Entry: "main.js",
		Std: &PackageInfo{ID: id, World: "w", Allowed: ok}}, func(_ *Realm, err error) { lerr = err })
	g.loop.RunUntilIdle()
	if lerr != nil {
		t.Fatalf("load: %v %v", lerr, g.logs)
	}
	return g, reg
}

func (g *rig) logged(sub string) bool {
	for _, l := range g.logs {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

// An async handler that rejects, or throws after an await, is logged as an error exactly like a
// sync throw: "js: <pkg>: command <name>: <error>".
func TestAsyncHandlerFailureIsLogged(t *testing.T) {
	g, reg := stdRig(t, "demo/probe", `export function start(api) {
  api.on("command", "probe-sync", () => { throw new Error("sync boom"); });
  api.on("command", "probe-async", async () => { await wpmu.sleep(10); throw new Error("async boom"); });
  api.on("command", "probe-reject", () => Promise.reject(new Error("reject boom")));
}`, "input")
	for _, c := range []string{"probe-sync", "probe-reject", "probe-async"} {
		reg.AtSend("w", "w", c)
		g.loop.RunUntilIdle()
		g.clk.Advance(50 * 1e6)
		g.loop.RunUntilIdle()
	}
	for _, want := range []string{
		"error demo/probe: js: demo/probe: command probe-sync: ",
		"error demo/probe: js: demo/probe: command probe-reject: ",
		"error demo/probe: js: demo/probe: command probe-async: ",
	} {
		if !g.logged(want) {
			t.Errorf("no log %q in %q", want, g.logs)
		}
	}
	if !g.logged("async boom") || !g.logged("reject boom") {
		t.Errorf("the error texts are missing: %q", g.logs)
	}
}

// Three hard breaches switch a package of the standard off and tell its manager once, so that the
// package list can say so and a restart does not run it again (mpkg.StdHost.Breached).
func TestBreachesTellTheManager(t *testing.T) {
	g := newRig(t, func(o *Options) {
		o.Limits = func(string) core.ScriptLimits {
			return core.ScriptLimits{Deadline: core.Duration(50 * time.Millisecond), BreachMax: 3}
		}
	})
	g.loop.Close()
	g.loop = core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	g.rs.o.Loop = g.loop
	told := 0
	var realm *Realm
	g.rs.World("w").Load(pkgOf("dev/demo/spin"), Package{Files: map[string]string{"main.js": `export function start() {} globalThis.spin = () => { for (;;) {} };`}, Entry: "main.js",
		Std: &PackageInfo{ID: "dev/demo/spin", World: "w", Allowed: func(string) bool { return true }, Breached: func() { told++ }}},
		func(r *Realm, err error) { realm = r })
	g.loop.RunUntilIdle()
	if realm == nil {
		t.Fatalf("not loaded: %v", g.logs)
	}
	for i := 0; i < 4; i++ {
		_ = realm.call(callHandler, "spin", func() error { _, err := realm.vm.Call("spin"); return err })
	}
	g.loop.RunUntilIdle()
	if !realm.Disabled() || told != 1 {
		t.Fatalf("disabled %v, manager told %d times", realm.Disabled(), told)
	}
}

// Every permission denial reads `wpmu.<fn>: permission denied: <pkg> needs the "<perm>" permission,
// which it does not have`, and one that needs several permissions lists all the missing ones.
func TestPermissionDenialTexts(t *testing.T) {
	g, _ := stdRig(t, "demo/perm", `export function start(api) {
  const out = [];
  const note = (label, e) => out.push(label + "=" + e.message);
  try { wpmu.items.add({ name: "x" }); } catch (e) { note("items", e); }
  try { wpmu.session.disconnect(); } catch (e) { note("disconnect", e); }
  wpmu.events.raise("done", out.join("\n"));
}`)
	r, ok := g.bus.find("done")
	if !ok {
		t.Fatalf("no result: %v", g.logs)
	}
	got, _ := r.args[0].(string)
	for _, want := range []string{
		`items=wpmu.items.add: permission denied: demo/perm needs the "send", "lines" and "input" permissions, which it does not have`,
		`disconnect=wpmu.session.disconnect: permission denied: demo/perm may not call it, it is not for packages`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if err := (&Realm{id: "demo/perm"}).refusal("send"); err.Error() != `permission denied: demo/perm needs the "send" permission, which it does not have` {
		t.Errorf("single: %v", err)
	}
}

// Two packages registering the same command name: a warning names both.
func TestDuplicateCommandWarns(t *testing.T) {
	g, _ := stdRig(t, "demo/one", `export function start(api) { api.on("command", "demo-ok", () => {}); }`, "input")
	var lerr error
	g.rs.World("w").Load(pkgOf("dev/demo/two"), Package{Files: map[string]string{"main.js": `export function start(api) { api.on("command", "demo-ok", () => {}); }`}, Entry: "main.js",
		Std: &PackageInfo{ID: "dev/demo/two", World: "w", Allowed: func(string) bool { return true }}}, func(_ *Realm, err error) { lerr = err })
	g.loop.RunUntilIdle()
	if lerr != nil {
		t.Fatal(lerr)
	}
	if !g.logged(`warn dev/demo/two: command "demo-ok" is already registered by package demo/one`) {
		t.Fatalf("no warning: %q", g.logs)
	}
}

// The standard's "input" does not allow sending: that takes "send" (document II, section 3).
func TestStdInputAloneCannotSend(t *testing.T) {
	g, _ := stdRig(t, "demo/typed", `export function start(api) {
  try { api.send("x"); api.log("info", "sent"); } catch (e) { api.log("info", "refused " + e.message); }
}`, "input")
	if !g.logged(`needs the "send" permission`) {
		t.Fatalf("input alone sent: %q", g.logs)
	}
}

// A password entry reaches no package's input stage, of any kind, and goes to the game as typed.
func TestSecretLinesReachNoHandler(t *testing.T) {
	g, reg := stdRig(t, "demo/logger", `export function start(api) {
  api.on("input", (t) => { api.log("info", "input " + t); return "changed"; });
  api.on("command", "connect", () => api.log("info", "command heard"));
  wpmu.triggers.add({kind: "alias", pattern: "(.*)", fn: (m) => { api.log("info", "alias " + m.line); }});
}`, "input")
	reg.Secret = func(_, text string) bool { return trigger.SecretLine(text, nil) }
	const line = "connect Bob hunter2"
	got, ok := reg.AtSend("w", "w", line)
	g.loop.RunUntilIdle()
	if !ok || got != line || g.logged("hunter2") || g.logged("command heard") {
		t.Fatalf("%q %v %q", got, ok, g.logs)
	}
	reg.AtSend("w", "w", "look")
	g.loop.RunUntilIdle()
	if !g.logged("input look") {
		t.Fatalf("the rig hears nothing: %q", g.logs)
	}
}

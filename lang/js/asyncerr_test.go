//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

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

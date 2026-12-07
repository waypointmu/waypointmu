//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

type yesAsker struct{}

func (yesAsker) Confirm(_ mpkg.Consent, f func(bool)) { f(true) }

// A .mudcpk JavaScript package runs in a realm of its own, in its world or client-wide, and
// again when a new run of the client opens the world.
func TestStandardJSPackagesRun(t *testing.T) {
	g := newRig(t, nil)
	data := t.TempDir()
	opts := mpkg.Options{DataDir: data, Asker: yesAsker{}, JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }}
	m := mpkg.NewManager(opts)
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	const targets = `"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}]`
	fail := func(msg string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s %v", msg, err)
		}
	}
	m.Install(mpkg.Request{World: "w", Arg: stdtest.File(t, key, "a.mudcpk",
		`{"format":1,"id":"me/js","kind":"world","version":"1.0.0","title":"J","scope":"world",`+targets+`,
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`,
		map[string]string{"main.js": `import { name } from "./lib.js"; export function start() { wpmu.events.raise("started", name); }`,
			"lib.js": `export const name = "world";`})}, fail)
	g.loop.RunUntilIdle()
	if startedCount(g) != 1 {
		t.Fatalf("not started: %v", g.logs)
	}
	m.Install(mpkg.Request{World: "w", Arg: stdtest.File(t, key, "g.mudcpk",
		`{"format":1,"id":"me/wide","kind":"extension","scope":"global","version":"1.0.0","title":"W",`+targets+`,
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`,
		map[string]string{"main.js": `export function start() { wpmu.events.raise("started", "client"); }`})}, fail)
	m.Commands().Package("w", "-g -e me/wide")
	g.loop.RunUntilIdle()
	if startedCount(g) != 2 {
		t.Fatalf("client-wide not started: %v", g.logs)
	}
	if _, ok := g.rs.World("").Realm("me/wide"); !ok {
		t.Fatalf("no client-wide realm: %v", g.logs)
	}
	if _, err := m.Disable("w", "me/js"); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.rs.World("w").Realm("me/js"); ok {
		t.Fatal("still running after being switched off")
	}
	if _, err := m.Enable("w", "me/js"); err != nil {
		t.Fatal(err)
	}
	g.loop.RunUntilIdle()

	// a new run
	next := newRig(t, nil)
	opts.JS = func(w string) mpkg.Target { return next.rs.PackageTarget(w) }
	m2 := mpkg.NewManager(opts)
	m2.Attach("w", next.rs.PackageTarget("w"))
	m2.StartClientWide()
	next.loop.RunUntilIdle()
	if startedCount(next) != 2 {
		t.Fatalf("after a restart: %d %s", startedCount(next), strings.Join(next.logs, "\n"))
	}
}

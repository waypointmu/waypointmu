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
		`{"format":1,"id":"dev/me/js","kind":"world","version":"1.0.0","title":"J","scope":"world",`+targets+`,
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`,
		map[string]string{"main.js": `import { name } from "./lib.js"; export function start() { wpmu.events.raise("started", name); }`,
			"lib.js": `export const name = "world";`})}, fail)
	g.loop.RunUntilIdle()
	if startedCount(g) != 1 {
		t.Fatalf("not started: %v", g.logs)
	}
	m.Install(mpkg.Request{World: "w", Arg: stdtest.File(t, key, "g.mudcpk",
		`{"format":1,"id":"dev/me/wide","kind":"extension","scope":"global","version":"1.0.0","title":"W",`+targets+`,
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`,
		map[string]string{"main.js": `export function start() { wpmu.events.raise("started", "client"); }`})}, fail)
	m.Commands().Package("w", "-g -e dev/me/wide")
	g.loop.RunUntilIdle()
	if startedCount(g) != 2 {
		t.Fatalf("client-wide not started: %v", g.logs)
	}
	if _, ok := g.rs.World("").Realm("dev/me/wide"); !ok {
		t.Fatalf("no client-wide realm: %v", g.logs)
	}
	if _, err := m.Disable("w", "dev/me/js"); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.rs.World("w").Realm("dev/me/js"); ok {
		t.Fatal("still running after being switched off")
	}
	if _, err := m.Enable("w", "dev/me/js"); err != nil {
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

// An entry that declared a library imports it by name; the library imports its own files; no
// other bare name resolves.
func TestStandardJSLibrary(t *testing.T) {
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	repo := stdtest.New(t)
	repo.LibAndUser("js", "dist/greet.js", map[string]string{
		"dist/greet.js": `import { word } from "./word.js"; export default () => word;`,
		"dist/word.js":  `export const word = "hello";`,
	}, "main.js", `import greet from "greet"; export function start() { wpmu.events.raise("started", greet()); }`)
	g := newRig(t, nil)
	m := mpkg.NewManager(mpkg.Options{DataDir: repo.DataDir(), Asker: yesAsker{}, JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	m.Install(mpkg.Request{World: "w", Arg: "c/waypointmu/user-js"}, func(msg string, err error) {
		if err != nil {
			t.Fatal(msg, err)
		}
	})
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("started"); !ok || r.args[0] != "hello" {
		t.Fatalf("the library was not imported: %v", g.logs)
	}
	// "update" with no name updates the library too, and the package using it starts again
	repo.Add(`{"format":1,"id":"c/waypointmu/greet-js","kind":"library","version":"1.1.0","title":"Greet",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"provides":[{"id":"greet","lang":"js","module":"dist/greet.js","version":"1.1.0"}]}`,
		map[string]string{"dist/greet.js": `export default () => "hello again";`})
	before := startedCount(g)
	m.Update("w", "", nil)
	g.loop.RunUntilIdle()
	if startedCount(g) != before+1 || g.bus.got[len(g.bus.got)-1].args[0] != "hello again" {
		t.Fatalf("after the library update: %v %v", g.bus.got, g.logs)
	}
}

// A library looks for ui._raw.read as it is imported, before start(api): it reads the files of
// the package that imports it and nothing else. A script that is no package has none.
func TestStandardJSLibraryReads(t *testing.T) {
	g := newRig(t, nil)
	m := mpkg.NewManager(mpkg.Options{DataDir: t.TempDir(), Asker: yesAsker{}, JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	m.Install(mpkg.Request{World: "w", Arg: stdtest.File(t, key, "a.mudcpk",
		`{"format":1,"id":"dev/me/reads","kind":"world","version":"1.0.0","title":"R","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`,
		map[string]string{"data.txt": "mine", "lib.js": `const read = wpmu.ui._raw.read; export default (p) => String(read(p));`,
			"main.js": `import r from "./lib.js"; export function start() { wpmu.events.raise("read", r("data.txt") + " " + r("../x") + " " + r("/etc/hosts")); }`})},
		func(msg string, err error) {
			if err != nil {
				t.Fatal(msg, err)
			}
		})
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("read"); !ok || r.args[0] != "mine null null" {
		t.Fatalf("read: %v %v", g.bus.got, g.logs)
	}
	g.mustLoad("w", "plain", `export function start() { wpmu.events.raise("plain", typeof wpmu.ui._raw.read); }`)
	if r, ok := g.bus.find("plain"); !ok || r.args[0] != "undefined" {
		t.Fatalf("a plain script: %v %v", g.bus.got, g.logs)
	}
}

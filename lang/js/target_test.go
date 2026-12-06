//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/session"
)

// An installed JavaScript package is started by its activation in a session: the package manager
// loads it through the world's JavaScript target (mpkg.Options.JS), its realm gets the manifest's
// <subscribe> list and the session's GNext client, and start(gnext) runs with gnext.package.id and
// gnext.world set; gnext.subscribe to the declared package is accepted.
func TestInstalledJSPackageStartsInSession(t *testing.T) {
	g := newRig(t, nil)
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: &gnTx{}})
	gc := gnext.New(gm, gnext.Options{Clock: g.clk})
	g.rs.o.GNext = gc
	if err := gc.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	if _, err := gm.Feed("w", []byte(`GNext.Core.Welcome {"edition":1,"features":{"GNext.Core":1,"GNext.Cmd":1,"GNext.Subscribe":1},"limits":{"max_body":16384,"max_subs":3}}`)); err != nil {
		t.Fatal(err)
	}

	const src = `export function start(gnext) {
  let sub = "ok";
  try { gnext.subscribe("Space.Contacts"); } catch (e) { sub = String(e.message); }
  wpmu.events.raise("started", gnext.package.id, gnext.world, sub);
}`
	m := mpkg.NewManager(mpkg.Options{DataDir: t.TempDir(), JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	if _, err := m.Library().Add(mpkg.NewCopy{ID: "contacts", Kind: mpkg.KindWPK, Version: mpkg.LibVersion{Version: "1", SHA256: "aa",
		Lang: "js", Entry: "main.js", Subscribe: []string{"Space.Contacts"}},
		Fill: func(d string) error {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(d, "main.js"), []byte(src), 0o644)
		}}); err != nil {
		t.Fatal(err)
	}

	var msg string
	var aerr error
	done := false
	m.Activate("w", "contacts", mpkg.ActivateOptions{}, func(s string, err error) { msg, aerr, done = s, err, true })
	g.loop.RunUntilIdle()
	if !done || aerr != nil {
		t.Fatalf("activate: done=%v err=%v msg=%q logs %v", done, aerr, msg, g.logs)
	}
	if strings.Contains(msg, "waits") || strings.Contains(msg, "no JavaScript") {
		t.Fatalf("package did not load: %q; logs %v", msg, g.logs)
	}
	r, ok := g.bus.find("started")
	if !ok {
		t.Fatalf("start did not run; msg %q logs %v", msg, g.logs)
	}
	if r.args[0] != "contacts" || r.args[1] != "w" {
		t.Fatalf("start(gnext) saw package %v world %v", r.args[0], r.args[1])
	}
	if r.args[2] != "ok" {
		t.Fatalf("declared package refused: %v", r.args[2])
	}
}

// luaRecorder is a Lua package target for the tests: it counts the Lua packages loaded into it.
type luaRecorder struct{ loads map[string]int }

func (*luaRecorder) Mudlet() bool { return false }
func (*luaRecorder) LoadMudlet(mpkg.Record, *mpkg.Archive, bool) error {
	return nil
}
func (l *luaRecorder) LoadWPK(r mpkg.Record, _ []byte) error {
	l.loads[r.Name]++
	return nil
}
func (*luaRecorder) Unload(mpkg.Record, bool)    {}
func (*luaRecorder) Owned(string) map[string]int { return nil }

// fakeConn is a connection that never delivers a line: a session opened over it is Connected.
type fakeConn struct{ ev chan net.Event }

func (c *fakeConn) Events() <-chan net.Event          { return c.ev }
func (*fakeConn) SendLine(string) error               { return nil }
func (*fakeConn) Write(string) error                  { return nil }
func (*fakeConn) SendProto(string, string, any) error { return nil }
func (*fakeConn) RequestEcho(bool)                    {}
func (*fakeConn) Resize(int, int)                     {}
func (*fakeConn) Close() error                        { return nil }

// addPkg puts a .wpk package in a manager's library: lang js, or lua when lang is "lua".
func addPkg(t *testing.T, m *mpkg.Manager, id, lang, src string) {
	t.Helper()
	if _, err := m.Library().Add(mpkg.NewCopy{ID: id, Kind: mpkg.KindWPK, Version: mpkg.LibVersion{Version: "1", SHA256: "aa",
		Lang: lang, Entry: "main." + lang},
		Fill: func(d string) error {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(d, "main."+lang), []byte(src), 0o644)
		}}); err != nil {
		t.Fatal(err)
	}
}

const startJS = `export function start(gnext) { wpmu.events.raise("started", gnext.package.id, gnext.world); }`

// openSession opens a session on loop over a fake connection, running OnOpen the way a client
// does: the world's JavaScript target gets the package manager's Attach. No GMCP is involved.
func openSession(t *testing.T, g *rig, pm *mpkg.Manager, world string) {
	t.Helper()
	sm := session.NewManager(g.loop, nil, session.Options{OnOpen: func(s *session.Session) {
		pm.Attach(s.World(), g.rs.PackageTarget(s.World()))
	}})
	t.Cleanup(sm.Close)
	if _, err := sm.Adopt(world, &fakeConn{ev: make(chan net.Event)}); err != nil {
		t.Fatal(err)
	}
	g.loop.RunUntilIdle()
}

// startedCount counts the "started" events the JavaScript packages raised.
func startedCount(g *rig) int {
	n := 0
	for _, r := range g.bus.got {
		if r.name == "started" {
			n++
		}
	}
	return n
}

// (a) A JavaScript-only world's enabled package starts when its session opens, with no GMCP: a
// fresh manager (a new process) over the installed library, then the session open.
func TestJSPackageStartsOnSessionOpenWithoutGMCP(t *testing.T) {
	dir := t.TempDir()
	first := newRig(t, nil)
	pm1 := mpkg.NewManager(mpkg.Options{DataDir: dir, JS: func(w string) mpkg.Target { return first.rs.PackageTarget(w) }})
	addPkg(t, pm1, "pinger", "js", startJS)
	done := false
	pm1.Activate("w", "pinger", mpkg.ActivateOptions{}, func(string, error) { done = true })
	first.loop.RunUntilIdle()
	if !done || startedCount(first) != 1 {
		t.Fatalf("activate did not start the package: started %d logs %v", startedCount(first), first.logs)
	}

	g := newRig(t, nil)
	pm := mpkg.NewManager(mpkg.Options{DataDir: dir, JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	openSession(t, g, pm, "w")
	if n := startedCount(g); n != 1 {
		t.Fatalf("session open started %d packages, want 1; logs %v", n, g.logs)
	}
	if r, _ := g.bus.find("started"); r.args[0] != "pinger" || r.args[1] != "w" {
		t.Fatalf("start saw %v", r.args)
	}
}

// (b) A disabled JavaScript package does not start when its session opens.
func TestDisabledJSPackageDoesNotStartOnSessionOpen(t *testing.T) {
	dir := t.TempDir()
	first := newRig(t, nil)
	pm1 := mpkg.NewManager(mpkg.Options{DataDir: dir, JS: func(w string) mpkg.Target { return first.rs.PackageTarget(w) }})
	addPkg(t, pm1, "pinger", "js", startJS)
	pm1.Activate("w", "pinger", mpkg.ActivateOptions{}, func(string, error) {})
	first.loop.RunUntilIdle()
	if _, err := pm1.Disable("w", "pinger"); err != nil {
		t.Fatal(err)
	}
	first.loop.RunUntilIdle()

	g := newRig(t, nil)
	pm := mpkg.NewManager(mpkg.Options{DataDir: dir, JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	openSession(t, g, pm, "w")
	if n := startedCount(g); n != 0 {
		t.Fatalf("disabled package started %d times; logs %v", n, g.logs)
	}
}

// (c) A world with a Lua and a JavaScript package loads each once: the Mudlet layer's Lua attach
// loads the Lua package, the session open loads the JavaScript one, and the JavaScript attach does
// not load the Lua package again.
func TestLuaAndJSPackagesEachLoadOnce(t *testing.T) {
	dir := t.TempDir()
	first := newRig(t, nil)
	lua1 := &luaRecorder{loads: map[string]int{}}
	pm1 := mpkg.NewManager(mpkg.Options{DataDir: dir,
		Target: func(string) mpkg.Target { return lua1 },
		JS:     func(w string) mpkg.Target { return first.rs.PackageTarget(w) }})
	addPkg(t, pm1, "pinger", "js", startJS)
	addPkg(t, pm1, "luapkg", "lua", "-- lua")
	pm1.Activate("w", "pinger", mpkg.ActivateOptions{}, func(string, error) {})
	pm1.Activate("w", "luapkg", mpkg.ActivateOptions{}, func(string, error) {})
	first.loop.RunUntilIdle()

	g := newRig(t, nil)
	lua := &luaRecorder{loads: map[string]int{}}
	pm := mpkg.NewManager(mpkg.Options{DataDir: dir,
		Target: func(string) mpkg.Target { return lua },
		JS:     func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	pm.Attach("w", lua) // the Mudlet layer starts on the world's Lua state
	if lua.loads["luapkg"] != 1 {
		t.Fatalf("Lua attach loaded luapkg %d times", lua.loads["luapkg"])
	}
	openSession(t, g, pm, "w")
	if lua.loads["luapkg"] != 1 {
		t.Fatalf("JavaScript attach loaded the Lua package again: %d", lua.loads["luapkg"])
	}
	if n := startedCount(g); n != 1 {
		t.Fatalf("JavaScript package started %d times, want 1; logs %v", n, g.logs)
	}
}

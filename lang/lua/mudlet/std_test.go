// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// A .mudcpk Lua package runs in a real Lua state: its world one in the world's, with the
// subscriptions its gmcp.xml names, and a client-wide one in the client's own.
func TestStandardLuaPackagesRun(t *testing.T) {
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: gnxSender{}})
	gh := newFakeHost()
	gc := gnext.New(gm, gnext.Options{Clock: core.NewFakeClock(gh.clock.Now())})
	if err := gc.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	if _, err := gm.Feed("w", []byte(`GNext.Core.Welcome {"edition":1,"features":{"GNext.Cmd":1,"GNext.Subscribe":1},"limits":{"max_body":16384,"max_subs":3}}`)); err != nil {
		t.Fatal(err)
	}
	world, global := newFakeHost(), newFakeHost()
	rt := lua.New(world, lua.Options{Clock: world.clock, GNext: &lua.GNextBinding{Client: gc}})
	grt := lua.New(global, lua.Options{Clock: global.clock, GNext: &lua.GNextBinding{Client: gc}})
	t.Cleanup(rt.Close)
	t.Cleanup(grt.Close)

	m := mpkg.NewManager(mpkg.Options{DataDir: t.TempDir(), Asker: yesAsker{},
		Target: func(string) mpkg.Target { return TargetFor(rt) },
		Global: func() mpkg.Target { return TargetFor(grt) }})
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	const targets = `"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}]`
	file := stdtest.File(t, key, "a.mudcpk", `{"format":1,"id":"dev/me/contacts","kind":"world","version":"1.0.0","title":"C","scope":"world",`+targets+`,
		"profiles":{"gmcp-plus":{"file":"gmcp.xml"}},"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`,
		map[string]string{
			"gmcp.xml": `<?xml version="1.0"?><gmcp xmlns="http://waypointmu.net/gmcp-plus/1" format="1"><subscribe pkg="Space.Contacts"/></gmcp>`,
			"main.lua": `function start(gnext)
  local ok = pcall(function() gnext:subscribe("Space.Contacts") end)
  local other = pcall(function() gnext:subscribe("Space.Nav") end)
  gnext:log("info", "contacts started " .. tostring(ok) .. " " .. tostring(other))
end`})
	fail := func(msg string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s %v", msg, err)
		}
	}
	m.Install(mpkg.Request{World: "w", Arg: file}, fail)
	if logs := strings.Join(world.logs, "\n"); !strings.Contains(logs, "contacts started true false") {
		t.Fatalf("world package:\n%s", logs)
	}
	if st, why := m.ActivationState("w", "dev/me/contacts"); st != mpkg.ActRunning {
		t.Fatal(st, why)
	}

	file = stdtest.File(t, key, "g.mudcpk", `{"format":1,"id":"dev/me/everywhere","kind":"extension","scope":"global","version":"1.0.0","title":"E",`+targets+`,
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`,
		map[string]string{"main.lua": `function start(gnext) gnext:log("info", "client-wide started") end`})
	m.Install(mpkg.Request{World: "w", Arg: file}, fail)
	if strings.Contains(strings.Join(global.logs, "\n"), "client-wide started") {
		t.Fatal("it ran before it was switched on")
	}
	var out []string
	m.Commands().Package("w", "-g -e dev/me/everywhere")
	out = global.logs
	if !strings.Contains(strings.Join(out, "\n"), "client-wide started") {
		st, why := m.ActivationState("", "dev/me/everywhere")
		t.Fatalf("client-wide package did not run (%s %s):\n%s", st, why, strings.Join(out, "\n"))
	}
	// a new run of the client starts it once
	global.logs = nil
	m2 := mpkg.NewManager(mpkg.Options{DataDir: m.DataFolder(), Global: func() mpkg.Target { return TargetFor(grt) }})
	m2.StartClientWide()
	m2.StartClientWide()
	if n := strings.Count(strings.Join(global.logs, "\n"), "client-wide started"); n != 1 {
		t.Fatalf("started %d times", n)
	}
}

// require reaches a declared library by name, the library its own files, and nothing else.
func TestStandardLuaLibrary(t *testing.T) {
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	repo := stdtest.New(t)
	repo.LibAndUser("lua", "greet/init.lua", map[string]string{
		"greet/init.lua": `local word = require("greet.word") return function() return word end`,
		"greet/word.lua": `return "hello"`,
	}, "main.lua", `function start(gnext)
  local greet = require("greet")
  local outside = pcall(require, "mine")
  gnext:log("info", "greeting " .. greet() .. " outside " .. tostring(outside))
end`)
	h := newFakeHost()
	rt := lua.New(h, lua.Options{Clock: h.clock})
	t.Cleanup(rt.Close)
	m := mpkg.NewManager(mpkg.Options{DataDir: repo.DataDir(), Asker: yesAsker{}, Target: func(string) mpkg.Target { return TargetFor(rt) }})
	m.Install(mpkg.Request{World: "w", Arg: "c/waypointmu/user-lua"}, func(msg string, err error) {
		if err != nil {
			t.Fatal(msg, err)
		}
	})
	if logs := strings.Join(h.logs, "\n"); !strings.Contains(logs, "greeting hello outside false") {
		st, why := m.ActivationState("w", "c/waypointmu/user-lua")
		t.Fatalf("%s %s:\n%s", st, why, logs)
	}
}

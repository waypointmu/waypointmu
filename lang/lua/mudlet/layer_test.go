// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"strings"
	"testing"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

func TestLoadLibrary(t *testing.T) {
	_, m, h := newTestLayer(t)
	if m.Err() != nil {
		t.Fatal(m.Err())
	}
	if errs := h.errors(); len(errs) > 0 {
		t.Fatalf("errors while loading:\n%s", strings.Join(errs, "\n"))
	}
	for _, g := range []string{"cecho", "decho", "hecho", "Geyser", "db", "gmod", "sendAll", "spairs"} {
		if m.env.RawGetString(g) == glua.LNil {
			t.Errorf("Mudlet's library did not define %s", g)
		}
	}
}

// An unfinished last line (echoLink with no newline after it) still shows when the Lua state was
// reloaded while the flush the old state scheduled was pending.
func TestOpenLineShownAfterReload(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `echo("before")`)
	if err := rt.Reload(); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Millisecond)
	h.echoes = nil
	run(t, rt, m, `echoLink("press me", "", "")`)
	h.advance(time.Millisecond)
	if got := strings.Join(h.echoed(), "|"); !strings.Contains(got, "press me") {
		t.Errorf("echoed %q", got)
	}
}

func run(t *testing.T, rt *lua.Runtime, m *Layer, code string) {
	t.Helper()
	if err := rt.Run(m.env, "test", "=test", code); err != nil {
		t.Fatal(err)
	}
}

func eval(t *testing.T, rt *lua.Runtime, m *Layer, expr string) glua.LValue {
	t.Helper()
	run(t, rt, m, "__result = "+expr)
	return m.env.RawGetString("__result")
}

func rgb(r, g, b uint8) *proto.Color { c := proto.RGB(r, g, b); return &c }

func spanText(sp []proto.Span) string {
	var b strings.Builder
	for _, s := range sp {
		b.WriteString(s.S)
	}
	return b.String()
}

func TestCechoColours(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `cecho("<red>hi <blue>there\n")`)
	if len(h.echoes) != 1 {
		t.Fatalf("echoes = %q", h.echoed())
	}
	sp := h.echoes[0]
	if spanText(sp) != "hi there" || len(sp) != 2 {
		t.Fatalf("spans = %+v", sp)
	}
	if *sp[0].Fg != *rgb(255, 0, 0) || *sp[1].Fg != *rgb(0, 0, 255) {
		t.Errorf("colours %v %v", sp[0].Fg, sp[1].Fg)
	}
	// An unfinished line is shown once the call has returned (the 0-delay flush).
	run(t, rt, m, `echo("partial")`)
	h.advance(0)
	if got := h.echoed(); got[len(got)-1] != "partial" {
		t.Errorf("echoed %q", got)
	}
}

func TestTriggerRestylesLine(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `tempTrigger("orc", function()
		if selectString("orc", 1) > -1 then setFgColor(255, 0, 0); replace("ORC") end
		seen = {line = line, m1 = matches[1]}
	end)`)
	res := rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: "an orc here"}}}, true)
	if !res.Modified || spanText(res.Spans) != "an ORC here" {
		t.Fatalf("result %+v", res)
	}
	if len(res.Spans) != 3 || res.Spans[1].S != "ORC" || *res.Spans[1].Fg != *rgb(255, 0, 0) {
		t.Errorf("spans %+v", res.Spans)
	}
	if got := eval(t, rt, m, `seen.line .. "|" .. seen.m1`).String(); got != "an orc here|orc" {
		t.Errorf("line/matches = %q", got)
	}
}

func TestRegexTriggerMatchesAndGag(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		tempRegexTrigger("^(?<who>\\w+) says '(.*)'$", function()
			said = {matches[1], matches[2], matches[3], matches.who}
		end)
		tempRegexTrigger("^spam", function() deleteLine() end)`)
	rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: "Bob says 'hi'"}}}, true)
	if got := eval(t, rt, m, `table.concat(said, ",")`).String(); got != "Bob says 'hi',Bob,hi,Bob" {
		t.Errorf("matches = %q", got)
	}
	if res := rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: "spam spam"}}}, true); !res.Gag {
		t.Errorf("deleteLine did not gag: %+v", res)
	}
}

func TestEchoInsideTrigger(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `tempTrigger("ping", function() echo(" [seen]") cecho("\n<green>pong") end)`)
	res := rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: "ping"}}}, true)
	if spanText(res.Spans) != "ping [seen]" {
		t.Errorf("line = %q", spanText(res.Spans))
	}
	if len(res.After) != 1 || spanText(res.After[0]) != "pong" || *res.After[0][0].Fg != *rgb(0, 255, 0) {
		t.Errorf("after = %+v", res.After)
	}
	h.advance(0)
	if len(h.echoes) != 0 {
		t.Errorf("echoed separately: %q", h.echoed())
	}
}

func TestAliases(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `
		tempAlias("^k (\\w+)$", function() send("kill " .. matches[2]) end)
		tempAlias("^k (\\w+)$", function() hits = (hits or 0) + 1 end)`)
	if !rt.OnInput("w", "k orc") {
		t.Fatal("alias did not take the line")
	}
	if rt.OnInput("w", "look") {
		t.Fatal("no alias should take look")
	}
	if strings.Join(h.sent, ";") != "kill orc" {
		t.Errorf("sent %q", h.sent)
	}
	if eval(t, rt, m, "hits").String() != "1" || eval(t, rt, m, "command").String() != "look" {
		t.Error("every matching alias fires and command holds the line")
	}
	run(t, rt, m, `expandAlias("k troll"); expandAlias("north")`)
	if strings.Join(h.sent, ";") != "kill orc;kill troll;north" {
		t.Errorf("sent %q", h.sent)
	}
}

func TestTimers(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		n, r = 0, 0
		tempTimer(1.5, function() n = n + 1 end)
		local k = tempTimer(1, function() n = n + 100 end)
		killTimer(k)
		rep = tempTimer(1, function() r = r + 1 end, true)`)
	h := rt.Host().(*fakeHost)
	h.advance(1400 * time.Millisecond)
	if eval(t, rt, m, "n").String() != "0" {
		t.Fatal("fired early")
	}
	h.advance(200 * time.Millisecond)
	if eval(t, rt, m, "n").String() != "1" {
		t.Errorf("n = %s", eval(t, rt, m, "n"))
	}
	h.advance(2 * time.Second)
	run(t, rt, m, `killTimer(rep)`)
	h.advance(5 * time.Second)
	if eval(t, rt, m, "r").String() != "3" {
		t.Errorf("repeating fired %s times, want 3", eval(t, rt, m, "r"))
	}
	if eval(t, rt, m, `exists(rep, "timer")`).String() != "0" {
		t.Error("killed timer still exists")
	}
}

func TestGMCP(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `
		got = {}
		registerAnonymousEventHandler("gmcp.Char", function(e, key) table.insert(got, e .. ">" .. key) end)
		registerAnonymousEventHandler("gmcp.Char.Vitals", function(e, key) table.insert(got, e .. ">" .. key .. ">" .. gmcp.Char.Vitals.hp) end)
		registerAnonymousEventHandler("sysProtocolEnabled", function(e, p) table.insert(got, e .. ">" .. p) end)`)
	rt.FireEventFor("w", "gmcp", proto.GmcpMsg{Package: "Char.Vitals", Data: []byte(`{"hp":10,"maxhp":20}`)}, true)
	want := "sysProtocolEnabled>GMCP,gmcp.Char>gmcp.Char.Vitals,gmcp.Char.Vitals>gmcp.Char.Vitals>10"
	if got := eval(t, rt, m, `table.concat(got, ",")`).String(); got != want {
		t.Errorf("events %q\nwant   %q", got, want)
	}
	h.sess.connected = true
	run(t, rt, m, `sendGMCP("Core.Supports.Add [\"Room 1\"]")`)
	if strings.Join(h.gmcp, ";") != `Core.Supports.Add ["Room 1"]` {
		t.Errorf("gmcp sent %q", h.gmcp)
	}
	// Char.Status is merged, not replaced.
	rt.FireEventFor("w", "gmcp", proto.GmcpMsg{Package: "Char.Status", Data: []byte(`{"a":1,"b":2}`)}, true)
	rt.FireEventFor("w", "gmcp", proto.GmcpMsg{Package: "Char.Status", Data: []byte(`{"b":3}`)}, true)
	if got := eval(t, rt, m, `gmcp.Char.Status.a .. gmcp.Char.Status.b`).String(); got != "13" {
		t.Errorf("merged Char.Status = %q", got)
	}
}

func TestFiles(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		home = getMudletHomeDir()
		local f = assert(io.open(home .. "/notes.txt", "w"))
		f:write("one\n", "two\n")
		f:close()
		lines = {}
		for l in io.lines(home .. "/notes.txt") do lines[#lines + 1] = l end
		table.save(home .. "/t.lua", {a = 1, b = {"x"}})
		loaded = {}
		table.load(home .. "/t.lua", loaded)
		exists = io.exists(home .. "/notes.txt")
		lfs.mkdir(home .. "/dir")
		isdir = lfs.attributes(home .. "/dir", "mode")
		bad, why = io.open("/etc/passwd")
		removed = os.remove(home .. "/notes.txt")`)
	checks := map[string]string{
		`home`: "/profile", `table.concat(lines, ",")`: "one,two", `loaded.a .. loaded.b[1]`: "1x",
		`tostring(exists)`: "true", `isdir`: "directory", `tostring(bad)`: "nil", `tostring(removed)`: "true",
	}
	for expr, want := range checks {
		if got := eval(t, rt, m, expr).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
	if why := eval(t, rt, m, "why").String(); !strings.Contains(why, "outside the Mudlet home") {
		t.Errorf("refusal = %q", why)
	}
}

func TestNotInstalled(t *testing.T) {
	h := newFakeHost()
	rt := lua.New(h, lua.Options{Clock: h.clock})
	defer rt.Close()
	m := New(Options{World: "w", Dir: t.TempDir()})
	err := rt.Use(m)
	if !errors.Is(err, ErrNotInstalled) || m.ScriptEnv() != nil {
		t.Fatalf("err = %v", err)
	}
	if len(h.errors()) == 0 || !strings.Contains(h.errors()[0], "not installed") {
		t.Errorf("no clear notice: %q", h.logs)
	}
	// Native Lua still runs, in its own environment.
	if err := rt.LoadString("native", `wpmu.send("hello", "w")`); err != nil {
		t.Fatal(err)
	}
	if strings.Join(h.sent, ";") != "hello" {
		t.Errorf("sent %q", h.sent)
	}
}

func TestReloadReinstalls(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	if err := rt.LoadString("user", `mine = 1; tempTrigger("x", function() end)`); err != nil {
		t.Fatal(err)
	}
	if err := rt.Reload(); err != nil {
		t.Fatal(err)
	}
	if m.env.RawGetString("cecho") == glua.LNil || m.env.RawGetString("mine").String() != "1" {
		t.Error("after Reload the library and the user's script should be back")
	}
}

func TestStubRaises(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	err := rt.Run(m.env, "test", "=test", `addRoom(1)`)
	if err == nil || !strings.Contains(err.Error(), "addRoom: not supported yet in WaypointMU") {
		t.Fatalf("err = %v", err)
	}
}

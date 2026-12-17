// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// newPrefsEngine is an engine with its own data folder, connected to a fake game as the saved
// world "w1" (session "game").
func newPrefsEngine(t *testing.T) (*Engine, *recorder, string) {
	t.Helper()
	t.Setenv("TFLIBDIR", "")
	data := t.TempDir()
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), DataDir: data, NoRC: true, HTTP: offlineHTTP()})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	g := newFakeGame(t)
	if _, err := e.Connect(WorldSpec{ID: "w1", Name: "game", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("game|game|Welcome") })
	return e, r, data
}

// fakeLibs is a $WPMU_SCRIPTLIBS checkout holding demo-ext (manifest and entry file).
func fakeLibs(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "demo-ext", "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(d, "demo-ext", "files", "demo-ext.js"), []byte("export function start() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(d, "demo-ext", "extension.json"), []byte(`{"id":"demo-ext","version":"0.1.2","kind":"extension","title":"T","summary":"S","permissions":["gmcp:Char","ui:world"]}`), 0o644)
	t.Setenv("WPMU_SCRIPTLIBS", d)
	return d
}

func TestLanguageSwitches(t *testing.T) {
	e, r, _ := newPrefsEngine(t)

	// Lua off in every world: /lua says where to turn it on
	e.SetScriptLanguages(LangSettings{LuaOff: true}, nil)
	e.Head().SendLine("game", `/lua wpmu.echo("ran")`)
	eventually(t, r, "lua off note", func() bool {
		return r.has("Lua is off for game (Preferences > Scripting > Languages).")
	})
	// the world switches it back on
	e.SetScriptLanguages(LangSettings{LuaOff: true}, map[string]WorldLangs{"w1": {Lua: "on"}})
	e.Head().SendLine("game", `/lua wpmu.echo("lua ran")`)
	eventually(t, r, "lua on in the world", func() bool { return r.has("lua ran") })

	// changing the world's Lua dialect stops its Lua state
	e.SetScriptLanguages(LangSettings{LuaOff: true}, map[string]WorldLangs{"w1": {Lua: "on", LuaMode: "mudlet"}})
	eventually(t, r, "lua_mode note", func() bool { return r.has("lua_mode for game is now mudlet") })
	var mode string
	_ = e.Do(func() { mode = e.luaMode("game") })
	if mode != "mudlet" {
		t.Fatalf("luaMode %q", mode)
	}

	// JavaScript off in this world only
	e.Head().SendLine("game", `/js wpmu.log.info("js " + (6*7))`)
	eventually(t, r, "js ran", func() bool { return r.has("js 42") })
	e.SetScriptLanguages(LangSettings{}, map[string]WorldLangs{"w1": {JS: "off"}})
	eventually(t, r, "js stopped", func() bool { return r.has("JavaScript is off for game") })
	e.Head().SendLine("game", `/js wpmu.log.info("again")`)
	eventually(t, r, "js off note", func() bool { return r.has("JS is off for game (Preferences > Scripting > Languages).") })
	// Lua is on again globally: the dispatch keeps working
	var luaOff, jsOff bool
	_ = e.Do(func() { luaOff, jsOff = e.luaDisabled("game"), e.jsDisabled("game") })
	if luaOff || !jsOff {
		t.Fatalf("lua off %v, js off %v", luaOff, jsOff)
	}
}

func TestScriptErrorsLog(t *testing.T) {
	e, r, _ := newPrefsEngine(t)
	e.SetScriptErrors("log", false)
	e.Head().SendLine("game", `/lua error("boom")`)
	eventually(t, r, "script-log event", func() bool { return len(r.named("script-log")) == 1 })
	time.Sleep(50 * time.Millisecond)
	if r.has("lua error") {
		t.Fatalf("the error reached the output:\n%s", r.dump())
	}
	log := e.ScriptLog()
	if len(log) != 1 || log[0].Lang != "lua" || log[0].World != "game" || !strings.Contains(log[0].Text, "boom") || log[0].Level != "error" {
		t.Fatalf("log %+v", log)
	}
	if strings.Contains(log[0].Text, "stack traceback") {
		t.Fatalf("stack trace kept: %q", log[0].Text)
	}
	// both: the output and the log
	e.SetScriptErrors("both", true)
	e.Head().SendLine("game", `/js throw new Error("bang")`)
	eventually(t, r, "js error in the output", func() bool { return r.has("js error") && r.has("bang") })
	eventually(t, r, "js error in the log", func() bool { return len(e.ScriptLog()) == 2 })
	e.ClearScriptLog()
	if n := len(e.ScriptLog()); n != 0 {
		t.Fatalf("cleared log has %d", n)
	}
	// output (the default): nothing is logged
	e.SetScriptErrors("output", true)
	e.Head().SendLine("game", `/lua error("quiet")`)
	eventually(t, r, "lua error in the output", func() bool { return r.has("quiet") })
	if n := len(e.ScriptLog()); n != 0 {
		t.Fatalf("output mode logged %d", n)
	}
}

func TestStripStack(t *testing.T) {
	for in, want := range map[string]string{
		"x.lua:1: boom\nstack traceback:\n\t[C]: in ?":    "x.lua:1: boom",
		"Error: bang\n    at f (a.js:1:2)\n    at <eval>": "Error: bang",
		"plain": "plain",
	} {
		if got := stripStack(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestExtensionSwitches(t *testing.T) {
	libs := fakeLibs(t)
	e, r, data := newPrefsEngine(t)
	const id = "demo-ext"

	exts := e.Extensions("game")
	if len(exts) < 1 || exts[0].ID != id {
		t.Fatalf("extensions %+v", exts)
	}
	c := exts[0]
	if !c.Enabled || !c.Global || c.Version != "0.1.2" || c.Signed || !strings.Contains(c.Source, "WPMU_SCRIPTLIBS") ||
		len(c.Permissions) != 2 || !c.Starts || c.Override != nil {
		t.Fatalf("demo-ext %+v", c)
	}

	// /extensions in TinyFugue: off for this world
	e.PlayerSend("game", "/extensions off demo-ext")
	eventually(t, r, "switched", func() bool { return r.has("demo-ext is off in game.") })
	sw := mpkg.LoadExtSwitches(data) // the file wpmu reads
	if sw.Enabled("game", id) || !sw.GlobalOn(id) {
		t.Fatalf("switches %+v", sw)
	}
	c = e.Extensions("game")[0]
	if c.Enabled || c.Override == nil || *c.Override {
		t.Fatalf("after off %+v", c)
	}
	// back to the global switch from the window
	if err := e.SetExtension("game", id, "default"); err != nil {
		t.Fatal(err)
	}
	if c = e.Extensions("game")[0]; !c.Enabled || c.Override != nil {
		t.Fatal("default did not restore the global switch")
	}
	if err := e.SetExtension("", id, "default"); err == nil {
		t.Fatal("the global switch has no default")
	}
	// off everywhere
	if err := e.SetExtension("", id, "off"); err != nil {
		t.Fatal(err)
	}
	if e.Extensions("game")[0].Enabled {
		t.Fatal("global off not followed")
	}
	_ = e.SetExtension("", id, "on")

	// developer mode: a folder in place of the installed copy
	dev := t.TempDir()
	if err := e.SetExtensionDev(id, dev); err == nil {
		t.Fatal("a folder without demo-ext.js was accepted")
	}
	_ = os.WriteFile(filepath.Join(dev, id+".js"), []byte("export function start() {}\n"), 0o644)
	if err := e.SetExtensionDev(id, dev); err != nil {
		t.Fatal(err)
	}
	var d string
	_ = e.Do(func() { d, _ = e.scriptLib(id) })
	if !sameDir(d, dev) {
		t.Fatalf("scriptLib %q, want the dev folder %q", d, dev)
	}
	c = e.Extensions("game")[0]
	if !c.Dev || c.Signed || c.Source != "development folder" {
		t.Fatalf("dev %+v", c)
	}
	e.PlayerSend("game", "/extensions list")
	eventually(t, r, "list", func() bool { return r.has("DEVELOPMENT (unsigned)") })
	if err := e.SetExtensionDev(id, ""); err != nil {
		t.Fatal(err)
	}
	_ = e.Do(func() { d, _ = e.scriptLib(id) })
	if !strings.HasPrefix(d, libs) {
		t.Fatalf("scriptLib after dev off %q", d)
	}
	if err := e.ReloadExtension("game", "nope"); err == nil {
		t.Fatal("reloaded an unknown extension")
	}
	if err := e.ReloadExtension("game", id); err != nil {
		t.Fatal(err)
	}
	if len(r.named("extensions")) == 0 {
		t.Fatal("no extensions event")
	}
}

func TestLibraryEntries(t *testing.T) {
	fakeLibs(t)
	e, _, _ := newPrefsEngine(t)
	ls := e.Libraries()
	if len(ls) != len(libNeeds) {
		t.Fatalf("%+v", ls)
	}
	by := map[string]LibEntry{}
	for _, l := range ls {
		by[l.ID] = l
	}
	if c, ok := by["demo-ext"]; ok {
		t.Fatalf("an extension is not a library: %+v", c)
	}
	if m := by[mudletLuaID]; m.Installed {
		t.Fatalf("mudlet-lua %+v", m)
	}
	if !newer("0.1.3", "0.1.2") || newer("0.1.2", "0.1.2") || !newer("1.0.0", "") {
		t.Fatal("newer")
	}
}

// The client starts no extension of its own; these tests need one it does start, so "demo-ext" is declared
// as one (its folder is made by fakeLibs).
func init() { extensionIDs = []string{"demo-ext"} }

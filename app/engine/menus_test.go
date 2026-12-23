// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui/wm"
)

func findEntry(es []wm.MenuEntry, title string) *wm.MenuEntry {
	for i := range es {
		if es[i].Title == title {
			return &es[i]
		}
	}
	return nil
}

// connectTwo opens worlds "a" and "b" on fake games.
func connectTwo(t *testing.T) (*Engine, *recorder) {
	t.Helper()
	ga, gb := newFakeGame(t), newFakeGame(t)
	e, r := newEngine(t)
	for _, w := range []struct {
		name string
		port int
	}{{"a", ga.port()}, {"b", gb.port()}} {
		if _, err := e.Connect(WorldSpec{Name: w.name, Host: "127.0.0.1", Port: w.port}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "greeting", func() bool { return r.has(w.name + "|game|Welcome to the test game.") })
	}
	return e, r
}

// A world's Lua menu item shows under Tools > <world> > Your scripts only while that world is in
// front, says whose it is, runs only then, and the user removes it.
func TestWorldMenusFollowTheWorldInFront(t *testing.T) {
	e, r := connectTwo(t)
	e.Exec("a", `/lua local m = wpmu.ui.menu.add{path = "Map/Show map", fn = function() wpmu.echo("SHOWN") end, shortcut = "Ctrl+Shift+M", tooltip = "the map"}; local id, n = m and m.id, m and m.notice ~= "" and m.notice or nil; wpmu.echo("ADDED " .. tostring(id) .. " " .. tostring(n) .. "")`)
	eventually(t, r, "added", func() bool { return r.has("ADDED 1 nil") })

	e.Foreground("a")
	var m wm.MenuModel
	eventually(t, r, "Tools > a", func() bool { m = e.MenuModel(); return m.Tools != nil })
	if m.Focus != "a" || m.Tools.Title != "a" || len(m.Tools.Children) != 1 {
		t.Fatalf("model %+v", m)
	}
	yours := m.Tools.Children[0]
	if yours.Title != "Your scripts" || !strings.Contains(yours.Hover, "your scripts in world a") {
		t.Fatalf("package submenu %+v", yours)
	}
	mp := findEntry(yours.Children, "Map")
	if mp == nil || len(mp.Children) != 1 || mp.Children[0].Command == nil {
		t.Fatalf("Map submenu %+v", yours.Children)
	}
	item := mp.Children[0]
	if item.Title != "Show map" || item.Command.Shortcut != "Ctrl+Shift+M" || !strings.Contains(item.Hover, "the map (your scripts in world a)") {
		t.Fatalf("item %+v", item)
	}
	if len(r.named("menus")) == 0 {
		t.Fatal("no menus event")
	}

	// another world in front: a's items are hidden and do not run
	e.Foreground("b")
	eventually(t, r, "b in front", func() bool { m = e.MenuModel(); return m.Focus == "b" })
	if m.Tools != nil {
		t.Fatalf("a's items show with b in front: %+v", m.Tools)
	}
	if err := e.RunMenuItem("a", item.Command.ID); err == nil {
		t.Fatal("a's item ran with b in front")
	}
	e.Foreground("a")
	if err := e.RunMenuItem("a", item.Command.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the item ran", func() bool { return r.has("SHOWN") })

	if n := e.RemovePackageMenuItems("a", ""); n != 1 {
		t.Fatalf("removed %d", n)
	}
	if m = e.MenuModel(); m.Tools != nil {
		t.Fatalf("still there: %+v", m.Tools)
	}
}

// A shortcut the app uses, or a TF /bind holds, is dropped with a notice; the item is still added.
func TestWorldMenuShortcutClashes(t *testing.T) {
	e, r := connectTwo(t)
	_ = e.Do(func() { e.setMenuPlatform("linux") })
	e.Exec("a", `/bind ^K = /echo bound`)
	e.Exec("a", `/lua local m = wpmu.ui.menu.add{path = "Q", fn = function() end, shortcut = "Ctrl+Q"}; local id, n = m and m.id, m and m.notice ~= "" and m.notice or nil; wpmu.echo("APP " .. tostring(n) .. "")`)
	eventually(t, r, "the app's key", func() bool { return r.has("APP ") })
	if !r.has("the app (Quit)") {
		t.Fatalf("no notice naming the app's Quit:\n%s", r.dump())
	}
	e.Exec("a", `/lua local m = wpmu.ui.menu.add{path = "K", fn = function() end, shortcut = "Ctrl+K"}; local id, n = m and m.id, m and m.notice ~= "" and m.notice or nil; wpmu.echo("BINDNOTE " .. tostring(n) .. "")`)
	eventually(t, r, "the bind", func() bool { return r.has("BINDNOTE ") })
	if !r.has("/bind ^K") {
		t.Fatalf("no notice naming the TF binding:\n%s", r.dump())
	}
	e.Foreground("a")
	m := e.MenuModel()
	if m.Tools == nil || len(m.Tools.Children[0].Children) != 2 {
		t.Fatalf("model %+v", m.Tools)
	}
	for _, c := range m.Tools.Children[0].Children {
		if c.Command.Shortcut != "" {
			t.Fatalf("a clashing shortcut was kept: %+v", c.Command)
		}
	}
}

// commands_user=deny refuses menu items as it refuses commands.
func TestWorldMenusFollowTheCommandsPolicy(t *testing.T) {
	e, r := connectTwo(t)
	e.SetWorldModes(WorldModes{Commands: map[string]string{"user": "deny"}}, nil)
	e.Exec("a", `/lua local id, n = wpmu.ui.menu.add{path = "No", fn = function() end}; wpmu.echo("DENIED " .. tostring(id) .. " " .. tostring(n) .. "")`)
	eventually(t, r, "the refusal", func() bool { return r.has("DENIED nil not allowed") })
}

// A Mudlet-style package owner "pkg:GUIFlex" is shown as GUIFlex, in the hover text too.
func TestCleanModelNamesPackages(t *testing.T) {
	c := wm.Command{ID: 1, Name: "Go", Package: "pkg:GUIFlex", World: "a", Menu: true, Enabled: true}
	m := cleanModel(wm.MenuModel{Focus: "a", Tools: &wm.MenuEntry{Title: "a", Children: []wm.MenuEntry{
		{Title: "pkg:GUIFlex", Hover: "package pkg:GUIFlex in world a", Children: []wm.MenuEntry{{Title: "Go", Hover: "package pkg:GUIFlex in world a", Command: &c}}},
	}}, Toolbar: []wm.Command{c}})
	p := m.Tools.Children[0]
	if p.Title != "GUIFlex" || p.Hover != "package GUIFlex in world a" || p.Children[0].Command.Package != "GUIFlex" || m.Toolbar[0].Package != "GUIFlex" {
		t.Fatalf("%+v", m)
	}
	if c.Package != "pkg:GUIFlex" {
		t.Fatal("the engine's command was changed")
	}
}

// The app's keys parse, and a shortcut step is turned into /bind's notation as the window does.
func TestAppShortcutsAndTFSequences(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for k := range AppShortcuts(goos) {
			if sc, err := wm.ParseShortcut(k); err != nil || sc == "" {
				t.Fatalf("%s: %q does not parse: %v", goos, k, err)
			}
		}
	}
	for _, c := range []struct{ step, goos, want string }{
		{"Ctrl+K", "linux", "^K"},
		{"Ctrl+K", "darwin", ""}, // Cmd never reaches TF
		{"Meta+K", "darwin", "^K"},
		{"Alt+K", "linux", "^[k"},
		{"F5", "linux", "^[[15~"},
		{"Alt+Up", "windows", "^[^[[A"},
		{"Shift+K", "linux", ""},
	} {
		if got := tfSeqOf(c.step, c.goos); got != c.want {
			t.Errorf("tfSeqOf(%q, %s) = %q, want %q", c.step, c.goos, got, c.want)
		}
	}
}

// JavaScript's wpmu.ui.menu goes through the client's MenuTarget: the world's set, shown under
// Tools > <world>, and it runs the script's onClick.
func TestJSWorldMenu(t *testing.T) {
	e, r := connectTwo(t)
	e.Exec("a", `/js const r = wpmu.ui.menu.add({path: "JS/Go", onClick() { wpmu.log.info("JSRAN") }}); wpmu.log.info("JSADDED " + r.id)`)
	eventually(t, r, "added", func() bool { return r.has("JSADDED") })
	e.Foreground("a")
	var m wm.MenuModel
	eventually(t, r, "Tools > a", func() bool { m = e.MenuModel(); return m.Tools != nil })
	var cmd *wm.Command
	var walk func(es []wm.MenuEntry)
	walk = func(es []wm.MenuEntry) {
		for _, x := range es {
			if x.Command != nil && x.Command.Name == "Go" {
				cmd = x.Command
			}
			walk(x.Children)
		}
	}
	walk(m.Tools.Children)
	if cmd == nil {
		t.Fatalf("no JS item in %+v", m.Tools)
	}
	if err := e.RunMenuItem("a", cmd.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "onClick", func() bool { return r.has("JSRAN") })
}

// An attached tab in front shows the menus of its world key, whose scripts run here; coming back
// to a direct world shows that world's again.
func TestAttachedTabMenuFocus(t *testing.T) {
	e, _ := connectTwo(t)
	const key, tab = "relay.example:4201 @sq", "@sq/7"
	_ = e.Do(func() {
		if e.att.byWin == nil {
			e.att.byWin = map[string]string{}
		}
		e.att.byWin[tab] = key
		set := e.wmFor(key).Commands()
		if _, _, err := set.Append(wm.Command{Name: "Relay item", Menu: true, Enabled: true}); err != nil {
			t.Error(err)
		}
	})
	e.Foreground("a")
	e.SetMenuFocus(tab)
	if m := e.MenuModel(); m.Focus != key || m.Tools == nil || m.Tools.Title != key {
		t.Fatalf("attached tab: %+v", m)
	}
	e.Foreground("a")
	if m := e.MenuModel(); m.Focus != "a" {
		t.Fatalf("back on a: focus %q", m.Focus)
	}
	e.SetMenuFocus("@other/1")
	if m := e.MenuModel(); m.Focus != "" || m.Tools != nil {
		t.Fatalf("a relay tab whose scripts do not run here: %+v", m)
	}
}

// /wpmu_menu in the player's own startup file (the lines run before any world is open) puts an item in
// Tools, replaces it when the file is loaded again, and clicking it runs the command in the world in
// front. This is how to have "Mudlet Repository..." in the Tools menu (the client no longer has it).
func TestWpmuMenuAddsAToolsItem(t *testing.T) {
	e, r := newEngine(t)
	e.Exec("", `/wpmu_menu add Tools/Mudlet Repository... = /mudletrepo`)
	e.Exec("", `/wpmu_menu add Mudlet Repository... = /mudletrepo`) // loaded twice, spelled either way: still one
	e.Exec("", `/wpmu_menu add Tests/Other = /echo hi`)
	e.Exec("", `/wpmu_menu list`)
	eventually(t, r, "the list", func() bool { return r.has("% Tests/Other") })
	g := newFakeGame(t)
	if _, err := e.Connect(WorldSpec{Name: "a", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("a|game|Welcome to the test game.") })
	e.Foreground("a")
	m := e.MenuModel()
	var item *wm.Command
	for _, a := range m.App {
		if a.Command != nil && a.Command.Name == "Mudlet Repository..." {
			if item != nil {
				t.Fatalf("two items: %+v", m.App)
			}
			item = a.Command
		}
	}
	if item == nil || item.World != "" || item.MenuPath != "" {
		t.Fatalf("app items %+v", m.App)
	}
	if err := e.RunMenuItem("", item.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the repository window", func() bool { return len(dialogNamesSeen(r)) == 1 })
	if got := dialogNamesSeen(r); got[0] != "mudletrepo" {
		t.Fatalf("opened %v", got)
	}
	e.Exec("", `/wpmu_menu del Tools/Mudlet Repository...`)
	e.Exec("", `/wpmu_menu del Nothing/Here`)
	eventually(t, r, "no such item", func() bool { return r.has("no item Nothing/Here") })
	for _, a := range e.MenuModel().App {
		if a.Command != nil && a.Command.Name == "Mudlet Repository..." {
			t.Fatalf("the item is still there: %+v", a)
		}
	}
}

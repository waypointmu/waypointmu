// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

func newMenus(t *testing.T) (*Menus, *CommandSet, *CommandSet, *int) {
	t.Helper()
	changes := 0
	m := NewMenus(func() { changes++ })
	a, n := NewCommandSet(nil, nil), NewCommandSet(nil, nil)
	m.Attach("Achaea", a)
	m.Attach("Nexus", n)
	return m, a, n, &changes
}

// TestWorldMenusFollowFocus: a world's items, toolbar buttons, palette entries and shortcuts exist
// only while the world is in front (25 3.6, D10, 7.1 "addon commands").
func TestWorldMenusFollowFocus(t *testing.T) {
	m, a, n, changes := newMenus(t)
	ran := 0
	id, notice, err := a.Append(Command{Owner: "pkg:generic-map", Package: "generic-map", Name: "Show map",
		MenuPath: "Map", Shortcut: "Ctrl+M", OnRun: func(string) { ran++ }})
	if err != nil || notice != "" {
		t.Fatalf("add: %v %q", err, notice)
	}
	if c, _ := a.Get(id); c.World != "Achaea" {
		t.Errorf("not tagged with its world: %+v", c)
	}
	tb, _ := n.Add(Command{Owner: "pkg:nx", Package: "nx", Name: "Nexus button", Toolbar: true})
	m.SetFocus("Achaea")
	if *changes == 0 {
		t.Error("no change notice")
	}
	mm := m.Model()
	if mm.Tools == nil || mm.Tools.Title != "Achaea" || len(mm.Tools.Children) != 1 {
		t.Fatalf("tools: %+v", mm.Tools)
	}
	pkg := mm.Tools.Children[0]
	if pkg.Title != "generic-map" || pkg.Hover != "package generic-map in world Achaea" ||
		pkg.Children[0].Title != "Map" || pkg.Children[0].Children[0].Command.ID != id {
		t.Errorf("package submenu: %+v", pkg)
	}
	if len(mm.Toolbar) != 1 || mm.Toolbar[0].World != "Achaea" { // the menu+toolbar item of Achaea only
		t.Errorf("toolbar with Achaea in front: %+v", mm.Toolbar)
	}
	if p := m.Palette("show"); len(p) != 1 || p[0].Label != "Achaea > generic-map > Map > Show map" {
		t.Errorf("palette: %+v", p)
	}
	if c, ok := m.Shortcut("ctrl+m"); !ok || c.ID != id {
		t.Errorf("shortcut with its world in front: %v %v", c, ok)
	}
	if err := m.Run("Nexus", tb); err == nil {
		t.Error("a world's command ran while another was in front")
	}
	if err := m.Run("Achaea", id); err != nil || ran != 1 {
		t.Errorf("run: %v %d", err, ran)
	}

	m.SetFocus("Nexus")
	mm = m.Model()
	if mm.Tools != nil || len(mm.Toolbar) != 1 || mm.Toolbar[0].ID != tb || mm.Toolbar[0].World != "Nexus" {
		t.Errorf("Nexus in front: tools %+v toolbar %+v", mm.Tools, mm.Toolbar)
	}
	if _, ok := m.Shortcut("Ctrl+M"); ok {
		t.Error("Achaea's shortcut works with Nexus in front")
	}
	if len(m.Palette("show")) != 0 {
		t.Error("Achaea's item is in the palette with Nexus in front")
	}
	if err := m.Run("Achaea", id); err == nil {
		t.Error("Achaea's item ran with Nexus in front")
	}
	m.Detach("Nexus")
	if m.Focus() != "" || m.World("Nexus") != nil {
		t.Error("detach")
	}
}

// TestMenusAppendOnly: a package changes and removes only what it added; another package's top
// menu is not its to add to; app-wide items are always shown.
func TestMenusAppendOnly(t *testing.T) {
	m, a, _, _ := newMenus(t)
	appID, _ := m.App().Add(Command{Owner: "ext:speech", Package: "speech", Name: "Voices", MenuPath: "Speech", Menu: true})
	mine, _ := a.Add(Command{Owner: "pkg:a", Package: "a", Name: "Mine", Top: "Achaea tools"})
	if a.Update("pkg:b", mine, func(c *Command) { c.Name = "Hijacked" }) || a.Remove("pkg:b", mine) {
		t.Error("another package changed or removed the item")
	}
	if _, err := a.SetShortcut("pkg:b", mine, "F5"); err == nil {
		t.Error("another package set the item's shortcut")
	}
	if _, err := a.Add(Command{Owner: "pkg:b", Package: "b", Name: "Mine too", Top: "achaea TOOLS"}); err == nil ||
		!strings.Contains(err.Error(), "belongs to package a in world Achaea") {
		t.Errorf("a package added to another's top menu: %v", err)
	}
	if _, err := a.Add(Command{Owner: "pkg:a", Package: "a", Name: "More", Top: "Achaea tools"}); err != nil {
		t.Errorf("a package adding to its own top menu: %v", err)
	}
	if !a.Update("pkg:a", mine, func(c *Command) { c.Checked = true }) {
		t.Error("the owner could not change its item")
	}
	m.SetFocus("Achaea")
	mm := m.Model()
	if len(mm.App) != 1 || mm.App[0].Title != "Speech" || mm.App[0].Children[0].Command.ID != appID {
		t.Errorf("app menus: %+v", mm.App)
	}
	if len(mm.Top) != 1 || mm.Top[0].Title != "Achaea tools" || len(mm.Top[0].Children) != 2 || mm.Tools != nil {
		t.Errorf("top menu: %+v tools %+v", mm.Top, mm.Tools)
	}
	m.LabelWorldMenus = true
	if mm = m.Model(); mm.Top[0].Title != "Achaea: Achaea tools" {
		t.Errorf("labelled: %q", mm.Top[0].Title)
	}
	m.SetFocus("Nexus")
	if mm = m.Model(); len(mm.App) != 1 || len(mm.Top) != 0 {
		t.Errorf("Nexus in front: app %+v top %+v", mm.App, mm.Top)
	}
	// the user may remove anything (right-click > Remove, /command remove)
	if !a.Remove("", mine) {
		t.Error("the user's remove")
	}
}

// TestMenusReservedTitles: no top-level menu titled like the app's menus or the security UI.
func TestMenusReservedTitles(t *testing.T) {
	m, a, _, _ := newMenus(t)
	for _, title := range []string{"File", "tools", " &Help ", "Security...", "Package Manager…", "Preferences", "Install...", "WORLD", "Permissions"} {
		if _, err := a.Add(Command{Owner: "pkg:a", Package: "a", Name: "x", Top: title}); err == nil {
			t.Errorf("top menu %q accepted", title)
		}
	}
	if _, err := a.Add(Command{Owner: "pkg:a", Package: "a", Name: "x", Top: "Install update"}); err != nil {
		t.Errorf("an ordinary title: %v", err)
	}
	if _, err := m.App().Add(Command{Owner: "ext:x", Name: "x", Top: "Mine"}); !errors.Is(err, ErrTopNoWorld) {
		t.Errorf("a top menu in the app-wide set: %v", err)
	}
	if _, err := a.Add(Command{Owner: "pkg:a", Name: "x", Top: "T", Toolbar: true}); !errors.Is(err, ErrTopToolbar) {
		t.Errorf("a toolbar-only top menu item: %v", err)
	}
	// a package's own submenu may use any title: it sits under the package's name
	if _, err := a.Add(Command{Owner: "pkg:a", Package: "a", Name: "Preferences", MenuPath: "File"}); err != nil {
		t.Errorf("titles inside the package submenu: %v", err)
	}
}

// TestMenusShortcuts: a world item's shortcut may not shadow the app's, an app-wide command's,
// another command's or a key binding; a clash drops the shortcut and says why.
func TestMenusShortcuts(t *testing.T) {
	m, a, n, _ := newMenus(t)
	m.Bound = func(world, sc string) (string, bool) {
		if world == "Achaea" && sc == "F9" {
			return "the key binding /bind F9", true
		}
		return "", false
	}
	if _, err := m.App().Add(Command{Owner: "ext:speech", Name: "Talk", Shortcut: "Ctrl+Shift+T"}); err != nil {
		t.Fatal(err)
	}
	keep, _, _ := a.Append(Command{Owner: "pkg:a", Package: "a", Name: "Keep", Shortcut: "Alt+K"})
	for sc, want := range map[string]string{
		"Ctrl+K":         "the app (Command palette)",
		"Ctrl+K, Ctrl+S": "the app (Command palette)",
		"Ctrl+Shift+T":   `the command "Talk" of your scripts`,
		"F9":             "/bind F9",
		"Alt+K":          `already used by the command "Keep"`,
		"Alt+K, X":       `already used by the command "Keep"`,
	} {
		id, notice, err := a.Append(Command{Owner: "pkg:b", Package: "b", Name: "Thief", Shortcut: sc})
		if err != nil || !strings.Contains(notice, want) {
			t.Errorf("%s: %v %q", sc, err, notice)
			continue
		}
		if c, _ := a.Get(id); c.Shortcut != "" || !strings.Contains(notice, "added without it") {
			t.Errorf("%s: kept the shortcut %+v", sc, c)
		}
	}
	// another world may use the same keys: only the world in front's are active
	if _, notice, _ := n.Append(Command{Owner: "pkg:b", Package: "b", Name: "Ok", Shortcut: "Alt+K"}); notice != "" {
		t.Errorf("another world's item: %q", notice)
	}
	// the app-wide set: the app's keys are refused too
	if _, notice, _ := m.App().Append(Command{Owner: "ext:x", Name: "Pal", Shortcut: "Ctrl+K"}); notice == "" {
		t.Error("an app-wide item took the app's shortcut")
	}
	if notice, err := a.SetShortcut("pkg:a", keep, "Ctrl+Q"); err != nil || notice == "" {
		t.Errorf("SetShortcut to the app's Quit: %q %v", notice, err)
	}
	if c, _ := a.Get(keep); c.Shortcut != "" {
		t.Errorf("SetShortcut kept a clash: %+v", c)
	}
	if notice, err := a.SetShortcut("pkg:a", keep, "Alt+Shift+K"); err != nil || notice != "" {
		t.Errorf("SetShortcut: %q %v", notice, err)
	}
	m.SetAppShortcuts(map[string]string{"Alt+Shift+J": "Jump"})
	if _, notice, _ := a.Append(Command{Owner: "pkg:a", Name: "K", Shortcut: "Ctrl+K"}); notice != "" {
		t.Errorf("after SetAppShortcuts, Ctrl+K: %q", notice)
	}
}

// TestCommandSetAddAsked: Deny refuses; Ask hides the item until the answer; a refusal removes it
// and tells the binding.
func TestCommandSetAddAsked(t *testing.T) {
	_, a, _, _ := newMenus(t)
	if _, _, err := a.AddAsked(Command{Owner: "pkg:a", Name: "x"}, func(func(bool)) perm.Decision { return perm.Deny }, nil); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("deny: %v", err)
	}
	var answer func(bool)
	ask := func(f func(bool)) perm.Decision { answer = f; return perm.Ask }
	id, _, err := a.AddAsked(Command{Owner: "pkg:a", Name: "Later"}, ask, nil)
	if err != nil || len(a.List()) != 0 {
		t.Fatalf("ask: %v %v", err, a.List())
	}
	answer(true)
	if l := a.List(); len(l) != 1 || l[0].ID != id {
		t.Errorf("after yes: %v", l)
	}
	var told []Command
	_, _, _ = a.AddAsked(Command{Owner: "pkg:a", Name: "No"}, ask, func(c Command) { told = append(told, c) })
	answer(false)
	if len(a.List()) != 1 || len(told) != 1 || told[0].Name != "No" {
		t.Errorf("after no: %v told %v", a.List(), told)
	}
	// answered inside the decision (a remembered answer reported at once)
	id2, _, _ := a.AddAsked(Command{Owner: "pkg:a", Name: "Now"}, func(f func(bool)) perm.Decision { f(true); return perm.Ask }, nil)
	if c, ok := a.Get(id2); !ok || c.Pending {
		t.Errorf("answered at once: %+v %v", c, ok)
	}
}

// TestMenusPackageOrderAndSeparators: Tools > <world> follows the world's package order, the
// user's own scripts last; separators sit in their menu and never run.
func TestMenusPackageOrderAndSeparators(t *testing.T) {
	m, a, _, _ := newMenus(t)
	m.PackageOrder = func(string) []string { return []string{"zeta", "alpha"} }
	for _, p := range []string{"", "alpha", "beta", "zeta"} {
		owner := ui.Owner("pkg:" + p)
		if p == "" {
			owner = "user"
		}
		if _, err := a.Add(Command{Owner: owner, Package: p, Name: "Item " + p, Menu: true}); err != nil {
			t.Fatal(err)
		}
	}
	sep, err := a.Add(Command{Owner: "pkg:alpha", Package: "alpha", Separator: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Add(Command{Owner: "pkg:alpha", Separator: true, Toolbar: true}); !errors.Is(err, ErrSeparator) {
		t.Errorf("a toolbar separator: %v", err)
	}
	if err := a.Run(sep, "Achaea"); err == nil {
		t.Error("a separator ran")
	}
	m.SetFocus("Achaea")
	var titles []string
	for _, e := range m.Model().Tools.Children {
		titles = append(titles, e.Title)
	}
	if strings.Join(titles, ",") != "zeta,alpha,beta,Your scripts" {
		t.Errorf("order: %v", titles)
	}
	alpha := m.Model().Tools.Children[1]
	if len(alpha.Children) != 2 || !alpha.Children[1].Separator {
		t.Errorf("alpha: %+v", alpha.Children)
	}
	for _, p := range m.Palette("") {
		if p.Command.Separator {
			t.Error("a separator in the palette")
		}
	}
}

// TestWMCommandsCarryTheWorld: a WM's set is its world's.
func TestWMCommandsCarryTheWorld(t *testing.T) {
	w, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "Dune"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := w.Commands().Add(Command{Owner: "pkg", Name: "Go"})
	if c, _ := w.Commands().Get(id); c.World != "Dune" || w.Commands().World() != "Dune" {
		t.Errorf("%+v", c)
	}
}

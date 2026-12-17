// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// menus.go: world menus (waypointmu docs/design/25-package-scope-activation.md 3.6, 5.4). One
// wm.Menus holds the app-wide items (client-level extensions and the user's own app menus) and
// every world's addon commands (its window manager's CommandSet, attached when the window manager
// is made). The world in front is the foreground session: its packages' items show under
// Tools > <world> (one submenu per package, "Your scripts" last), its own top-level menus between
// Tools and Window, and its toolbar buttons after the app's; another world's never show. Every
// change sends the window the model ("menus" event); the native macOS menu and the in-window menu
// bar both draw it.
//
// Who may add items is the commands_* policy (addoncmds.go), shared with addon commands: one
// remembered answer per package and world covers both (perm.RequestMenu / RequestCommands). A
// shortcut may not shadow the app's own keys (AppShortcuts, per platform), an app-wide command's or
// a TF key binding in effect (Bound); a clash drops the shortcut with a notice to the script.

import (
	"runtime"

	"github.com/waypointmu/gtfparser"
	"strings"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

type menuState struct {
	reg  *wm.Menus
	goos string // the platform whose app shortcuts apply ("" runtime.GOOS; tests set it)
}

// menuReg is the client's menu registry, made on first use. On the loop.
func (e *Engine) menuReg() *wm.Menus {
	if e.menu.reg != nil {
		return e.menu.reg
	}
	m := wm.NewMenus(e.menusChanged)
	e.menu.reg = m
	m.SetAppShortcuts(AppShortcuts(e.menuGOOS()))
	m.Bound = func(_ string, sc string) (string, bool) { return e.tfBound(sc, e.menuGOOS()) }
	m.PackageOrder = func(world string) []string {
		var out []string
		for _, r := range e.pkgManager().List(world) {
			out = append(out, mpkg.OwnerOf(r.Name), r.Name)
		}
		return out
	}
	if s := e.fg; s != nil {
		m.SetFocus(s.id())
	}
	return m
}

func (e *Engine) menuGOOS() string {
	if e.menu.goos != "" {
		return e.menu.goos
	}
	return runtime.GOOS
}

// setMenuPlatform makes the app's keys a platform's (tests). On the loop.
func (e *Engine) setMenuPlatform(goos string) {
	e.menu.goos = goos
	e.menuReg().SetAppShortcuts(AppShortcuts(goos))
}

// menusChanged sends the window the model of the world in front (coalesced: newest wins).
func (e *Engine) menusChanged() {
	if e.menu.reg == nil {
		return
	}
	e.emitEvent("", "menus", "menus", cleanModel(e.menu.reg.Model()))
}

// menuFocus follows the foreground session.
func (e *Engine) menuFocus(world string) {
	if e.menu.reg != nil {
		e.menu.reg.SetFocus(world)
	}
}

// cleanModel names packages as the user knows them: the runtime owner "pkg:GUIFlex" is GUIFlex.
func cleanModel(m wm.MenuModel) wm.MenuModel {
	m.App = cleanEntries(m.App)
	if m.Tools != nil {
		t := cleanEntry(*m.Tools)
		m.Tools = &t
	}
	m.Top = cleanEntries(m.Top)
	for i := range m.Toolbar {
		m.Toolbar[i].Package = pkgName(m.Toolbar[i].Package)
	}
	return m
}

func cleanEntries(es []wm.MenuEntry) []wm.MenuEntry {
	for i := range es {
		es[i] = cleanEntry(es[i])
	}
	return es
}

func cleanEntry(e wm.MenuEntry) wm.MenuEntry {
	e.Title = pkgName(e.Title)
	e.Hover = strings.ReplaceAll(e.Hover, "package pkg:", "package ")
	if e.Command != nil {
		c := *e.Command
		c.Package = pkgName(c.Package)
		e.Command = &c
	}
	e.Children = cleanEntries(e.Children)
	return e
}

func pkgName(p string) string { return strings.TrimPrefix(p, "pkg:") }

// AppShortcuts are the app's own keys on a platform, which no package's menu item may shadow, in
// the notation of wm.ParseShortcut (Qt's: on macOS "Ctrl" is Cmd and "Meta" the Control key).
// They are what menu.go's native menu, components/menu/MenuBar.tsx and global-keys.ts take.
func AppShortcuts(goos string) map[string]string {
	if goos == "darwin" {
		return map[string]string{
			"Ctrl+Q": "Quit", "Ctrl+H": "Hide", "Ctrl+Alt+H": "Hide others", "Ctrl+,": "Settings",
			"Ctrl+N": "New connection", "Ctrl+O": "Worlds", "Ctrl+I": "Connection settings",
			"Ctrl+Shift+D": "Suspend", "Ctrl+Shift+R": "Resume", "Ctrl+W": "Close session",
			"Ctrl+Z": "Undo", "Ctrl+Shift+Z": "Redo", "Ctrl+X": "Cut", "Ctrl+C": "Copy", "Ctrl+V": "Paste",
			"Ctrl+A": "Select all", "Ctrl+E": "Object editor", "Ctrl+Shift+E": "Editor", "Ctrl+F": "Find",
			"Ctrl+Shift+H": "History", "Ctrl+Alt+I": "Developer tools", "Ctrl+M": "Minimize",
			"Ctrl+Meta+F": "Full screen", "Ctrl+?": "Help", "F1": "Help", "F12": "Developer tools",
			"Meta+Tab": "Next world", "Meta+Shift+Tab": "Previous world", "Meta+R": "History",
			"Meta+O": "Panel focus", "Meta+X": "Panel keys", "PgUp": "Page up", "PgDown": "Page down",
			"Alt+1": "World 1", "Alt+2": "World 2", "Alt+3": "World 3", "Alt+4": "World 4", "Alt+5": "World 5",
			"Alt+6": "World 6", "Alt+7": "World 7", "Alt+8": "World 8", "Alt+9": "World 9",
		}
	}
	keys := map[string]string{
		"Ctrl+Shift+N": "New connection", "Ctrl+O": "Worlds", "Alt+Return": "Connection settings",
		"Ctrl+Shift+D": "Suspend", "Ctrl+Shift+R": "Resume", "Ctrl+Shift+W": "Close session",
		"Ctrl+,": "Settings", "Ctrl+Q": "Quit", "Ctrl+Z": "Undo", "Ctrl+Shift+Z": "Redo",
		"Ctrl+X": "Cut and the panel keys", "Ctrl+C": "Copy", "Ctrl+V": "Paste", "Ctrl+A": "Select all",
		"Ctrl+F": "Find", "Ctrl+Shift+F": "Find", "Ctrl+E": "Object editor", "Ctrl+Shift+E": "Editor",
		"Ctrl+R": "History", "Ctrl+Alt+I": "Developer tools", "F1": "Help", "F12": "Developer tools",
		"Ctrl+Tab": "Next world", "Ctrl+Shift+Tab": "Previous world", "PgUp": "Page up", "PgDown": "Page down",
		"Alt+F": "File menu", "Alt+E": "Edit menu", "Alt+V": "View menu", "Alt+T": "Tools menu", "Alt+H": "Help menu",
		"Alt+F4": "Close window",
	}
	for _, d := range "123456789" {
		keys["Alt+"+string(d)] = "World " + string(d)
	}
	return keys
}

// tfBound reports a TF key binding (/bind, /def -b) on the first step of a shortcut: the key
// would never reach the menu item. The step is turned into /bind's notation as the window does
// (lib/tfkeys.ts): only keys with the physical Control key, Alt, function keys and arrows have
// one; Cmd on macOS never reaches TF.
func (e *Engine) tfBound(sc, goos string) (string, bool) {
	first, _, _ := strings.Cut(sc, ", ")
	seq := tfSeqOf(first, goos)
	if seq == "" {
		return "", false
	}
	if _, ok := e.in.FindKey(gtfparser.PrintToAscii(seq)); ok {
		return "the TF key binding /bind " + seq, true
	}
	return "", false
}

var tfFKeys = map[string]string{"f1": "11", "f2": "12", "f3": "13", "f4": "14", "f5": "15", "f6": "17", "f7": "18",
	"f8": "19", "f9": "20", "f10": "21", "f11": "23", "f12": "24", "ins": "2", "insert": "2", "del": "3", "delete": "3",
	"pgup": "5", "pageup": "5", "pgdown": "6", "pagedown": "6"}
var tfArrows = map[string]string{"up": "A", "down": "B", "right": "C", "left": "D", "home": "H", "end": "F"}

// tfSeqOf is one normalised shortcut step ("Ctrl+Alt+K") in /bind's notation, or "".
func tfSeqOf(step, goos string) string {
	parts := strings.Split(step, "+")
	key := parts[len(parts)-1]
	if key == "" && len(parts) > 1 { // "Ctrl++"
		key = "+"
	}
	ctrl, alt := false, false
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "Ctrl":
			if goos == "darwin" {
				return "" // Cmd
			}
			ctrl = true
		case "Meta":
			if goos != "darwin" {
				return "" // the Windows key
			}
			ctrl = true
		case "Alt":
			alt = true
		}
	}
	mod := ""
	if alt {
		mod = "^["
	}
	lk := strings.ToLower(key)
	if n, ok := tfFKeys[lk]; ok && !ctrl {
		return mod + "^[[" + n + "~"
	}
	if a, ok := tfArrows[lk]; ok && !ctrl {
		return mod + "^[[" + a
	}
	if len([]rune(key)) != 1 {
		return ""
	}
	if ctrl && !alt {
		c := key[0]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return "^" + strings.ToUpper(key)
		}
		if key == "[" {
			return "^["
		}
		return ""
	}
	if alt && !ctrl {
		return mod + strings.ToLower(key)
	}
	return ""
}

// ---- where a script's items go (lang/lua.MenuHost, js.Options.MenuTarget) ----

// MenuTarget implements lang/lua.MenuHost: a world's scripts and packages add to the world's set
// under its commands_* policy; scripts with no world (the console before any world) to the app's.
func (h luaHost) MenuTarget(world, owner string) (wm.MenuTarget, bool) {
	return h.e.menuTargetFor(world, h.e.principal(world, owner), ui.Owner(nzs(owner, "user")))
}

// jsMenuTarget is js.Options.MenuTarget.
func (e *Engine) jsMenuTarget(world string, p perm.Principal) (wm.MenuTarget, bool) {
	o := ui.Owner("pkg:" + p.ID)
	if p.Kind == perm.Extension {
		o = ui.Owner("ext:" + p.ID)
	}
	return e.menuTargetFor(world, p, o)
}

func (e *Engine) menuTargetFor(world string, p perm.Principal, owner ui.Owner) (wm.MenuTarget, bool) {
	reg := e.menuReg()
	pkgShown := ""
	switch p.Kind {
	case perm.WorldPkg:
		pkgShown = mpkg.OwnerOf(p.ID)
	case perm.Extension:
		pkgShown = p.ID
	}
	pm := e.scr().pm
	if p.Kind == perm.Extension || world == "" {
		// app menus: a client-level extension's need ui:client; the user's own follow commands_user
		t := wm.MenuTarget{Set: reg.App(), Owner: owner, Package: pkgShown}
		if p.Kind == perm.Extension {
			if pm == nil {
				return wm.MenuTarget{}, false
			}
			t.Decide = func(answer func(bool)) perm.Decision {
				d := pm.Check(p, perm.UIClient)
				if d == perm.Ask {
					pm.Request(p, perm.UIClient, "add menus to the whole window", answer)
				}
				return d
			}
			return t, true
		}
		t.Decide = e.menuDecide(world, p)
		return t, true
	}
	m := e.wmFor(world)
	if m == nil {
		return wm.MenuTarget{}, false
	}
	return wm.MenuTarget{Set: m.Commands(), Owner: owner, Package: pkgShown, Decide: e.menuDecide(world, p)}, true
}

// menuDecide is ui:menu under the commands_* policy of p's scope; Ask takes the answer given for
// its commands or menus earlier (one answer covers both) or asks.
func (e *Engine) menuDecide(world string, p perm.Principal) wm.Decide {
	return func(answer func(bool)) perm.Decision {
		policy := e.commandPolicy(world, perm.ScopeOf(p))
		pm := e.scr().pm
		if pm == nil {
			if policy == perm.Ask {
				return perm.Deny
			}
			return policy
		}
		d := pm.MenuDecision(p, policy)
		if d == perm.Ask {
			where := "Tools > " + nzs(world, "the app's menus")
			pm.RequestMenu(p, policy, "add menu items under "+where+" and commands to the toolbar", answer)
		}
		return d
	}
}

// ---- the window's side ----

// MenuModel is what the window draws for the world in front: the app-wide items, Tools > <world>,
// the world's own top-level menus and the toolbar (also sent as the "menus" event on every change).
func (e *Engine) MenuModel() wm.MenuModel {
	var m wm.MenuModel
	_ = e.Do(func() { m = cleanModel(e.menuReg().Model()) })
	return m
}

// SetMenuFocus records the tab in front when it is not one of this engine's sessions: an attached
// world's tab, whose scripts run here under its world key (attached.go), shows that world's menus;
// another (a relay's world whose scripts do not run here) none.
func (e *Engine) SetMenuFocus(window string) {
	_ = e.Do(func() {
		k, ok := e.att.byWin[window]
		if !ok {
			k = ""
		}
		e.menuReg().SetFocus(k)
	})
}

// RunMenuItem runs a menu item or toolbar button: world "" for an app-wide one; a world's runs
// only while that world is in front.
func (e *Engine) RunMenuItem(world string, id int) error {
	var err error
	_ = e.Do(func() { err = e.menuReg().Run(world, id) })
	return err
}

// RemoveMenuItem is the user's right-click > Remove on one item (any owner's).
func (e *Engine) RemoveMenuItem(world string, id int) bool {
	ok := false
	_ = e.Do(func() {
		if set := e.menuSet(world); set != nil {
			ok = set.Remove("", id)
		}
	})
	return ok
}

// RemovePackageMenuItems removes every item a package added in a world (pkg as the menu shows it;
// "" the user's own scripts), and reports how many.
func (e *Engine) RemovePackageMenuItems(world, pkg string) int {
	n := 0
	_ = e.Do(func() {
		set := e.menuSet(world)
		if set == nil {
			return
		}
		for _, c := range set.List() {
			if c.Menu && pkgName(c.Package) == pkg && set.Remove("", c.ID) {
				n++
			}
		}
	})
	return n
}

func (e *Engine) menuSet(world string) *wm.CommandSet {
	reg := e.menuReg()
	if world == "" {
		return reg.App()
	}
	return reg.World(world)
}

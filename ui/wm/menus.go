// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Menus puts the app-wide addon commands and every world's together for a front end (docs/design/
// 25-package-scope-activation.md 3.6, 5.4): the menu bar, the toolbar, the command palette and the
// shortcuts, with a world's items shown only while that world is in front. One per client;
// loop-owned.
//
// The front end's model is MenuModel (Model): the app-wide items (client-level packages and the
// user, anywhere in the menu bar, always shown), Tools > <world> with one submenu per package of
// the world in front, the world's own top-level menus (after the app's menus, before Help) and the
// toolbar. Every change, and every change of the world in front, calls the changed function given
// to NewMenus; the front end then reads Model again (a GUI redraws its menu bar, wpmu its palette).
type Menus struct {
	app      *CommandSet
	worlds   map[string]*CommandSet
	focus    string
	appKeys  map[string]string // the app's own shortcuts: key sequence -> what it does
	changed  func()
	detached map[*CommandSet]bool
	hooked   map[*CommandSet]bool

	// Bound reports a key binding in effect for world that is not a command (a TF /bind, a
	// Mudlet key): what holds the sequence. Nil: none.
	Bound func(world, shortcut string) (by string, ok bool)
	// PackageOrder is a world's package order (the World manager's Packages section, 5.2): the
	// package submenus under Tools > <world> follow it; packages it does not list come after, by
	// name. Nil: by name.
	PackageOrder func(world string) []string
	// LabelWorldMenus prefixes a world's own top-level menus with the world's name (Preferences >
	// Scripting > Addon commands, "label world menus with the world name"; default off).
	LabelWorldMenus bool
}

// MenuTarget is where a script's menu items go, as a host decides it for a language binding
// (wpmu.ui.menu in Lua and JS).
type MenuTarget struct {
	// Set is the world's commands (a world package, the user's own scripts) or the app-wide set,
	// Menus.App (a client-level package).
	Set *CommandSet
	// Owner owns the items (what Update and Remove check); Package is shown to the user ("" for
	// the user's own scripts).
	Owner   ui.Owner
	Package string
	// Decide is the permission decision: perm.UIMenu under the commands_* policy
	// (perm.Manager.MenuDecision, RequestMenu) for a world's set, perm.UIClient for the app's.
	// Nil allows.
	Decide Decide
}

// DefaultAppShortcuts are the app's own shortcuts a package may not shadow, until the front end
// names its own (SetAppShortcuts). Ctrl stands for Cmd on macOS, as in Qt's key sequences.
var DefaultAppShortcuts = map[string]string{
	"Ctrl+Q": "Quit", "Ctrl+W": "Close", "Ctrl+N": "New world", "Ctrl+O": "Open world", "Ctrl+S": "Save",
	"Ctrl+P": "Print", "Ctrl+K": "Command palette", "Ctrl+,": "Preferences", "Ctrl+C": "Copy",
	"Ctrl+V": "Paste", "Ctrl+X": "Cut", "Ctrl+Z": "Undo", "Ctrl+Shift+Z": "Redo", "Ctrl+Y": "Redo",
	"Ctrl+A": "Select all", "Ctrl+F": "Find", "Ctrl+G": "Find next", "Ctrl+T": "New tab",
	"Ctrl+Tab": "Next world", "Ctrl+Shift+Tab": "Previous world", "F1": "Help", "Ctrl+=": "Zoom in",
	"Ctrl+-": "Zoom out", "Ctrl+0": "Actual size",
}

// NewMenus returns an empty registry with an app-wide set; changed (may be nil) runs after every
// change.
func NewMenus(changed func()) *Menus {
	m := &Menus{worlds: map[string]*CommandSet{}, changed: changed, detached: map[*CommandSet]bool{}, hooked: map[*CommandSet]bool{}}
	m.SetAppShortcuts(DefaultAppShortcuts)
	m.app = NewCommandSet(nil, nil)
	m.hook(m.app)
	return m
}

// SetAppShortcuts replaces the app's own shortcuts (sequence -> what it does).
func (m *Menus) SetAppShortcuts(keys map[string]string) {
	m.appKeys = map[string]string{}
	for k, v := range keys {
		if sc, err := ParseShortcut(k); err == nil && sc != "" {
			m.appKeys[sc] = v
		}
	}
}

// App is the app-wide set: client-level packages' and the user's app menus (ui:client).
func (m *Menus) App() *CommandSet { return m.app }

// Attach adds world's set (its WM.Commands()): the set is tagged with the world, and shortcuts
// added to it are checked against the app's. A second Attach for the world replaces the first.
func (m *Menus) Attach(world string, s *CommandSet) {
	if old := m.worlds[world]; old != nil && old != s {
		m.Detach(world)
	}
	s.SetWorld(world)
	m.worlds[world] = s
	delete(m.detached, s)
	m.hook(s)
	m.notify()
}

// Detach removes world's set (the world closed).
func (m *Menus) Detach(world string) {
	s := m.worlds[world]
	if s == nil {
		return
	}
	delete(m.worlds, world)
	s.taken = nil
	m.detached[s] = true
	if m.focus == world {
		m.focus = ""
	}
	m.notify()
}

// RenameWorld moves world's set (and the focus, when it is in front) to its new name.
func (m *Menus) RenameWorld(world, newName string) {
	s := m.worlds[world]
	if s == nil || world == newName {
		return
	}
	delete(m.worlds, world)
	s.RenameWorld(newName)
	m.worlds[newName] = s
	if m.focus == world {
		m.focus = newName
	}
	m.notify()
}

func (m *Menus) hook(s *CommandSet) {
	s.taken = m.taken
	if !m.hooked[s] {
		m.hooked[s] = true
		s.watchers = append(s.watchers, func() {
			if !m.detached[s] {
				m.notify()
			}
		})
	}
}

// taken is a set's check of a shortcut against everything outside it: the app's own shortcuts,
// for a world's set the app-wide commands' too, and key bindings in effect.
func (m *Menus) taken(s *CommandSet, sc string) (string, bool) {
	for k, what := range m.appKeys {
		if ShortcutShadows(k, sc) {
			return fmt.Sprintf("the app (%s)", what), true
		}
	}
	if s != m.app {
		for _, c := range m.app.cmds {
			if ShortcutShadows(c.Shortcut, sc) {
				return fmt.Sprintf("the command %q of %s", c.Name, ownerText(*c)), true
			}
		}
	}
	if m.Bound != nil {
		if by, ok := m.Bound(s.world, sc); ok {
			return by, true
		}
	}
	return "", false
}

// World is world's set (nil when not attached).
func (m *Menus) World(world string) *CommandSet { return m.worlds[world] }

// SetFocus records the world in front (the selected tab; "" for none) and, when it changed,
// tells the front end: its menus and toolbar follow.
func (m *Menus) SetFocus(world string) {
	if m.focus == world {
		return
	}
	m.focus = world
	m.notify()
}

// Focus is the world in front.
func (m *Menus) Focus() string { return m.focus }

func (m *Menus) notify() {
	if m.changed != nil {
		m.changed()
	}
}

// MenuEntry is one entry of the menu model: a submenu (Children), an item (Command) or a
// separator.
type MenuEntry struct {
	Title     string      `json:"title"`
	Hover     string      `json:"hover,omitempty"` // "package <name> in world <world>": who owns it
	Separator bool        `json:"separator,omitempty"`
	Command   *Command    `json:"command,omitempty"`
	Children  []MenuEntry `json:"children,omitempty"`
}

// MenuModel is what a front end draws for the world in front.
type MenuModel struct {
	// Focus is the world in front ("" none).
	Focus string `json:"focus"`
	// App are the app-wide items as a tree by menu path: each root entry is a top-level menu
	// ("Speech") or, with no path, an item the front end puts in its Tools menu. Always shown.
	// Append-only: the front end adds them after the app's own items of a menu of the same title.
	App []MenuEntry `json:"app,omitempty"`
	// Tools is Tools > <world>: one submenu per package (and "Your scripts"), in the world's
	// package order. Nil when the world in front has no items.
	Tools *MenuEntry `json:"tools,omitempty"`
	// Top are the world's own top-level menus, placed after the app's menus, before Help.
	Top []MenuEntry `json:"top,omitempty"`
	// Toolbar are the toolbar buttons: the app-wide ones, then the world in front's.
	Toolbar []Command `json:"toolbar,omitempty"`
}

// Model is the menu model for the world in front.
func (m *Menus) Model() MenuModel { return m.ModelFor(m.focus) }

// ModelFor is the menu model with world in front.
func (m *Menus) ModelFor(world string) MenuModel {
	mm := MenuModel{Focus: world}
	var appMenu []Command
	for _, c := range m.app.List() {
		if c.Menu {
			appMenu = append(appMenu, c)
		}
		if c.Toolbar {
			mm.Toolbar = append(mm.Toolbar, c)
		}
	}
	mm.App = tree(appMenu, "")
	s := m.worlds[world]
	if s == nil {
		return mm
	}
	byPkg := map[string][]Command{}
	tops := map[string][]Command{}
	var topOrder []string
	for _, c := range s.List() {
		if c.Toolbar {
			mm.Toolbar = append(mm.Toolbar, c)
		}
		if !c.Menu {
			continue
		}
		if c.Top != "" {
			k := normTitle(c.Top)
			if _, ok := tops[k]; !ok {
				topOrder = append(topOrder, k)
			}
			tops[k] = append(tops[k], c)
			continue
		}
		byPkg[c.Package] = append(byPkg[c.Package], c)
	}
	if len(byPkg) > 0 {
		tools := &MenuEntry{Title: world, Hover: "menus of the packages in world " + world}
		for _, p := range m.packageOrder(world, byPkg) {
			cs := byPkg[p]
			tools.Children = append(tools.Children, MenuEntry{Title: pkgTitle(p), Hover: ownerText(cs[0]), Children: tree(cs, ownerText(cs[0]))})
		}
		mm.Tools = tools
	}
	for _, k := range topOrder {
		cs := tops[k]
		title := cs[0].Top
		if m.LabelWorldMenus {
			title = world + ": " + title
		}
		mm.Top = append(mm.Top, MenuEntry{Title: title, Hover: ownerText(cs[0]), Children: tree(cs, ownerText(cs[0]))})
	}
	return mm
}

func pkgTitle(p string) string {
	if p == "" {
		return "Your scripts"
	}
	return p
}

// packageOrder is the packages of byPkg in the world's order, the rest by name, the user's own
// scripts last.
func (m *Menus) packageOrder(world string, byPkg map[string][]Command) []string {
	var out []string
	seen := map[string]bool{}
	if m.PackageOrder != nil {
		for _, p := range m.PackageOrder(world) {
			if _, ok := byPkg[p]; ok && !seen[p] && p != "" {
				out = append(out, p)
				seen[p] = true
			}
		}
	}
	var rest []string
	for p := range byPkg {
		if !seen[p] && p != "" {
			rest = append(rest, p)
		}
	}
	sort.Strings(rest)
	out = append(out, rest...)
	if _, ok := byPkg[""]; ok {
		out = append(out, "")
	}
	return out
}

// tree builds menu entries from commands by their menu paths ("Map/Tools"), in the order they
// were added; hover, when set, goes on every entry.
func tree(cs []Command, hover string) []MenuEntry {
	var root []MenuEntry
	for _, c := range cs {
		var parts []string
		for p := range strings.SplitSeq(c.MenuPath, "/") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		at := &root
		for _, p := range parts {
			i := slices.IndexFunc(*at, func(e MenuEntry) bool { return e.Command == nil && !e.Separator && e.Title == p })
			if i < 0 {
				*at = append(*at, MenuEntry{Title: p, Hover: hover})
				i = len(*at) - 1
			}
			at = &(*at)[i].Children
		}
		cp := c
		h := hover
		if h == "" {
			h = ownerText(c)
		}
		if c.Separator {
			*at = append(*at, MenuEntry{Separator: true, Hover: h})
			continue
		}
		if c.Tooltip != "" {
			h = c.Tooltip + " (" + h + ")"
		}
		*at = append(*at, MenuEntry{Title: c.Name, Hover: h, Command: &cp})
	}
	return root
}

// PaletteEntry is one line of a command palette: the app-wide commands and the world in front's.
type PaletteEntry struct {
	// Label is where it is: "Speech > Voices" for an app item, "Achaea > generic-map > Map > Show
	// map" for a world's (world, package, menu path, name).
	Label   string  `json:"label"`
	Owner   string  `json:"owner"` // OwnerText
	Command Command `json:"command"`
}

// Palette lists the commands a palette offers for the world in front whose label matches q
// (case-insensitive substring; an id as text matches that id): the app-wide ones, then the
// world's, by id. Separators are left out.
func (m *Menus) Palette(q string) []PaletteEntry {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []PaletteEntry
	add := func(c Command, prefix []string) {
		if c.Separator {
			return
		}
		parts := append([]string{}, prefix...)
		if c.Top != "" {
			parts = append(parts, c.Top)
		}
		for p := range strings.SplitSeq(c.MenuPath, "/") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		parts = append(parts, c.Name)
		label := strings.Join(parts, " > ")
		if q == "" || strings.Contains(strings.ToLower(label), q) || fmt.Sprint(c.ID) == q {
			out = append(out, PaletteEntry{Label: label, Owner: ownerText(c), Command: c})
		}
	}
	for _, c := range m.app.List() {
		add(c, nil)
	}
	if s := m.worlds[m.focus]; s != nil {
		for _, c := range s.List() {
			add(c, []string{m.focus, pkgTitle(c.Package)})
		}
	}
	return out
}

// Shortcut finds the command a key sequence runs now: an app-wide one, else one of the world in
// front (a world's shortcuts act only while it is in front).
func (m *Menus) Shortcut(shortcut string) (Command, bool) {
	sc, err := ParseShortcut(shortcut)
	if err != nil || sc == "" {
		return Command{}, false
	}
	sets := []*CommandSet{m.app}
	if s := m.worlds[m.focus]; s != nil {
		sets = append(sets, s)
	}
	for _, s := range sets {
		for _, c := range s.List() {
			if strings.EqualFold(c.Shortcut, sc) {
				return c, true
			}
		}
	}
	return Command{}, false
}

// Run activates command id of world ("" for an app-wide one); a world's commands run only while
// it is in front.
func (m *Menus) Run(world string, id int) error {
	if world == "" {
		return m.app.Run(id, m.focus)
	}
	if world != m.focus {
		return fmt.Errorf("the world %s is not in front; its commands run only while it is", world)
	}
	s := m.worlds[world]
	if s == nil {
		return fmt.Errorf("no commands in world %s", world)
	}
	return s.Run(id, world)
}

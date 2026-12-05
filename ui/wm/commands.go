// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Addon commands (docs/design/13-ui-api.md "Menubar items and verbs", 16-standard-library.md
// "Addon commands"): named commands a package puts on the client's toolbar and in its command
// palette and menu (Mudlet 5.x's addCommand family, and the same for JS and TF). Each command
// belongs to the package (owner) that added it; the user sees which and can remove it. Whether an
// owner may add commands at all is the host's decision (perm.UICommands, per scope: user scripts,
// installed packages, world packages), made before Add.
//
// The commands of a world live in its WM (WM.Commands); a host without a window manager keeps a
// CommandSet of its own. Every change raises a WM event of kind "commands"; heads re-read the list.
//
// World menus (docs/design/25-package-scope-activation.md 3.6, 5.4): a world's set is tagged with
// the world (Command.World) and its commands are shown only while that world is in front: its menu
// items under Tools > <world> > <package> or the world's own top-level menu (Command.Top), its
// toolbar buttons on the toolbar. The app-wide set (Menus.App) holds client-level packages' and
// the user's app menus. Menus (menus.go) puts the sets together for a front end. Everything is
// append-only: a package names only what it added (Update and Remove check the owner), reserved
// titles cannot be used for a top-level menu, and a shortcut that shadows the app's, an app-wide
// command's, another command's or a key binding in effect is refused at Add (the item is added
// without it).

// Command is one addon command.
type Command struct {
	ID      int      `json:"id"`
	Owner   ui.Owner `json:"owner"`             // the package or script that added it
	Package string   `json:"package,omitempty"` // shown to the user ("" for the user's own scripts)
	// Sink is who its activation is delivered to, when that is not Owner: a language binding that
	// routes events by its own owner (the Mudlet layer's "mudlet:<world>") while the command
	// belongs to the package that added it.
	Sink     ui.Owner `json:"-"`
	Name     string   `json:"name"`
	Icon     string   `json:"icon,omitempty"`
	Tooltip  string   `json:"tooltip,omitempty"`
	MenuPath string   `json:"menuPath,omitempty"` // where it goes in the menu ("Speech/Voices")
	Shortcut string   `json:"shortcut,omitempty"` // a key sequence ("Ctrl+Shift+S", "Ctrl+K, Ctrl+S")
	Menu     bool     `json:"menu"`               // in the menu and the command palette
	Toolbar  bool     `json:"toolbar"`            // a toolbar button
	Enabled  bool     `json:"enabled"`
	Checked  bool     `json:"checked,omitempty"`
	Pinned   bool     `json:"pinned,omitempty"`  // kept on the toolbar when it overflows
	Pulse    *Pulse   `json:"pulse,omitempty"`   // the button pulses between two colours
	Pending  bool     `json:"pending,omitempty"` // added, waiting for the user's permission: not shown
	// World is the world the command belongs to ("" for the app-wide set): stamped by the set.
	// A world's commands are shown only while that world is in front (25 3.6, D10).
	World string `json:"world,omitempty"`
	// Top puts a world's menu item in the world's own top-level menu of that title (placed after
	// the app's menus, before Help) instead of under Tools > <world> > <package> (25 3.6, D11).
	Top string `json:"top,omitempty"`
	// Separator is a separator line in the menu at MenuPath (no name, nothing to run).
	Separator bool `json:"separator,omitempty"`
	// OnRun, when set, is called on activation instead of delivering "command:<id>:click" to the
	// owner (bindings that keep the script's function themselves: wpmu.ui.menu).
	OnRun func(session string) `json:"-"`
}

// Pulse is a toolbar button's attention pulse.
type Pulse struct {
	Color1   string `json:"color1"`
	Color2   string `json:"color2"`
	Interval int    `json:"interval"` // ms
}

// CommandSet is one world's addon commands (or, with no world, the app-wide ones). Loop-owned.
type CommandSet struct {
	next     int
	cmds     map[int]*Command
	changed  func()
	callback func(owner ui.Owner, e ui.Event)
	world    string
	watchers []func()
	// taken reports a shortcut held outside this set (the app's, an app-wide command's, a key
	// binding in effect): Menus installs it when the set is attached.
	taken func(set *CommandSet, shortcut string) (by string, ok bool)
}

// SetWorld tags the set with its world: every command added from now on carries it.
func (s *CommandSet) SetWorld(world string) { s.world = world }

// RenameWorld retags a world's set and its commands with the world's new name (the world was
// renamed while open). An app-wide set is left alone.
func (s *CommandSet) RenameWorld(newName string) {
	if s.world == "" {
		return
	}
	s.world = newName
	for _, c := range s.cmds {
		c.World = newName
	}
}

// World is the world the set belongs to ("" for an app-wide set).
func (s *CommandSet) World() string { return s.world }

// NewCommandSet returns an empty set; changed runs after every change, callback delivers a
// command's activation to its owner (both may be nil).
func NewCommandSet(changed func(), callback func(owner ui.Owner, e ui.Event)) *CommandSet {
	return &CommandSet{cmds: map[int]*Command{}, changed: changed, callback: callback}
}

// MaxShortcutSteps is how many steps a shortcut sequence may have (as Qt's QKeySequence).
const MaxShortcutSteps = 4

// Errors Add returns; the message is what a script is told.
var (
	ErrNoName          = errors.New("a command needs a name to show")
	ErrMenuPathToolbar = errors.New(`a menu path needs a menu item to go in, so it cannot be used with surfaces = "toolbar"`)
	ErrShortcutToolbar = errors.New(`a shortcut needs a menu item to hang on, so it cannot be used with surfaces = "toolbar"`)
	ErrTopNoWorld      = errors.New("only a world's menu items can have a top-level menu of their own; app-wide items name their place in the menu path")
	ErrTopToolbar      = errors.New(`a top-level menu needs a menu item to go in, so it cannot be used with surfaces = "toolbar"`)
	ErrSeparator       = errors.New("a separator is a menu line: it has no toolbar button and no shortcut")
)

// ReservedMenuTitles are the titles a package's top-level menu may not take: the app's own menus
// and the security UI's (25 3.6). Compared without case, "&" mnemonics and a trailing "...".
var ReservedMenuTitles = []string{"File", "Edit", "View", "World", "Worlds", "Tools", "Window", "Help",
	"Preferences", "Settings", "Security", "Permissions", "Package Manager", "Packages", "Install"}

// ReservedTitle reports whether title is one of ReservedMenuTitles.
func ReservedTitle(title string) bool {
	t := normTitle(title)
	for _, r := range ReservedMenuTitles {
		if t == normTitle(r) {
			return true
		}
	}
	return false
}

func normTitle(t string) string {
	t = strings.ReplaceAll(t, "&", "")
	t = strings.TrimSpace(t)
	for {
		u := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(t, "..."), "\u2026"))
		if u == t {
			break
		}
		t = u
	}
	return strings.ToLower(strings.Join(strings.Fields(t), " "))
}

// ShortcutShadows reports whether two normalised key sequences clash: equal, or one is a prefix
// of the other (the app's "Ctrl+K" would never let "Ctrl+K, Ctrl+S" through, and the other way
// round).
func ShortcutShadows(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	as, bs := strings.Split(strings.ToLower(a), ", "), strings.Split(strings.ToLower(b), ", ")
	n := min(len(as), len(bs))
	return slices.Equal(as[:n], bs[:n])
}

// ParseShortcut checks a key sequence: up to MaxShortcutSteps steps separated by ", ", each
// modifiers joined by "+" and one key ("Ctrl+Shift+S", "F5", "Ctrl++", "Ctrl+,"). It returns the
// sequence normalised (modifiers in a fixed order, as typed otherwise).
func ParseShortcut(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	var steps []string
	for rest := s; rest != ""; {
		// a step ends at ", " (or "," at the end); "," alone or after "+" is the comma key
		i := -1
		for j := 1; j < len(rest); j++ {
			if rest[j] == ',' && rest[j-1] != '+' {
				i = j
				break
			}
		}
		step := rest
		if i >= 0 {
			step, rest = rest[:i], strings.TrimLeft(rest[i+1:], " ")
		} else {
			rest = ""
		}
		norm, err := shortcutStep(strings.TrimSpace(step))
		if err != nil {
			return "", fmt.Errorf("%q is not a key sequence: %w", s, err)
		}
		steps = append(steps, norm)
	}
	if len(steps) > MaxShortcutSteps {
		return "", fmt.Errorf("%q has %d steps; a shortcut has at most %d", s, len(steps), MaxShortcutSteps)
	}
	return strings.Join(steps, ", "), nil
}

var shortcutMods = []string{"Ctrl", "Alt", "Shift", "Meta"}

func shortcutStep(step string) (string, error) {
	if step == "" {
		return "", errors.New("an empty step")
	}
	var parts []string
	for rest := step; rest != ""; {
		if rest == "+" {
			parts = append(parts, "+")
			break
		}
		i := strings.IndexByte(rest, '+')
		if i < 0 {
			parts = append(parts, rest)
			break
		}
		if i == 0 { // "+" as the key, then more: not a valid step
			return "", fmt.Errorf("%q", step)
		}
		parts = append(parts, rest[:i])
		rest = rest[i+1:]
		if rest == "" {
			return "", fmt.Errorf("%q ends with a +", step)
		}
	}
	key := parts[len(parts)-1]
	var mods []string
	for _, p := range parts[:len(parts)-1] {
		found := ""
		for _, m := range shortcutMods {
			if strings.EqualFold(p, m) || (m == "Ctrl" && strings.EqualFold(p, "control")) || (m == "Meta" && strings.EqualFold(p, "cmd")) {
				found = m
			}
		}
		if found == "" {
			return "", fmt.Errorf("%q is not a modifier", p)
		}
		if !slices.Contains(mods, found) {
			mods = append(mods, found)
		}
	}
	if !validKey(key) {
		return "", fmt.Errorf("%q is not a key", key)
	}
	slices.SortFunc(mods, func(a, b string) int { return slices.Index(shortcutMods, a) - slices.Index(shortcutMods, b) })
	if len(key) == 1 {
		key = strings.ToUpper(key)
	}
	return strings.Join(append(mods, key), "+"), nil
}

var namedKeys = map[string]bool{"esc": true, "escape": true, "tab": true, "backspace": true, "return": true, "enter": true,
	"ins": true, "insert": true, "del": true, "delete": true, "pause": true, "print": true, "home": true, "end": true,
	"left": true, "up": true, "right": true, "down": true, "pgup": true, "pgdown": true, "pageup": true, "pagedown": true,
	"space": true, "menu": true, "help": true}

func validKey(k string) bool {
	if len([]rune(k)) == 1 {
		return true
	}
	lk := strings.ToLower(k)
	if namedKeys[lk] {
		return true
	}
	if len(lk) >= 2 && lk[0] == 'f' {
		n := 0
		for _, c := range lk[1:] {
			if c < '0' || c > '9' {
				return false
			}
			n = n*10 + int(c-'0')
		}
		return n >= 1 && n <= 35
	}
	return false
}

// Add checks c and adds it, returning its id. Name is required; a menu path or a shortcut needs
// the menu surface; a shortcut must parse and not be one another command holds (the error names
// it). Neither surface set means both. In a world's set a shortcut clash is not an error: the
// command is added without the shortcut (Append says why).
func (s *CommandSet) Add(c Command) (int, error) {
	id, _, err := s.Append(c)
	return id, err
}

// Append is Add that also returns a notice when the command was added without something it asked
// for (a shortcut that shadows another, 25 3.6): what the script is told.
func (s *CommandSet) Append(c Command) (id int, notice string, err error) {
	c.Name = strings.TrimSpace(c.Name)
	c.Top = strings.TrimSpace(c.Top)
	c.World = s.world
	if c.Separator {
		if c.Toolbar || c.Shortcut != "" {
			return 0, "", ErrSeparator
		}
		c.Menu = true
	} else if c.Name == "" {
		return 0, "", ErrNoName
	}
	if !c.Menu && !c.Toolbar {
		c.Menu, c.Toolbar = true, true
	}
	if !c.Menu && c.MenuPath != "" {
		return 0, "", ErrMenuPathToolbar
	}
	if !c.Menu && c.Shortcut != "" {
		return 0, "", ErrShortcutToolbar
	}
	if c.Top != "" {
		switch {
		case s.world == "":
			return 0, "", ErrTopNoWorld
		case !c.Menu:
			return 0, "", ErrTopToolbar
		case ReservedTitle(c.Top):
			return 0, "", fmt.Errorf("%q is the title of one of the app's own menus; a package's menu needs a title of its own", c.Top)
		}
		for _, o := range s.cmds {
			if o.Top != "" && normTitle(o.Top) == normTitle(c.Top) && o.Owner != c.Owner {
				return 0, "", fmt.Errorf("the menu %q belongs to %s; a package adds only to its own menus", o.Top, ownerText(*o))
			}
		}
	}
	if c.Shortcut != "" {
		sc, err := ParseShortcut(c.Shortcut)
		if err != nil {
			return 0, "", err
		}
		c.Shortcut = sc
		if why := s.shortcutClash(sc, 0); why != "" {
			if s.world == "" && s.taken == nil {
				return 0, "", errors.New(why)
			}
			notice = fmt.Sprintf("%s, so %q was added without it", why, c.Name)
			c.Shortcut = ""
		}
	}
	s.next++
	c.ID = s.next
	c.Enabled = !c.Separator
	s.cmds[c.ID] = &c
	s.notify()
	return c.ID, notice, nil
}

// shortcutClash says why sc may not be used by a command of this set ("" when it may); except
// is a command of the set to leave out (the one being changed).
func (s *CommandSet) shortcutClash(sc string, except int) string {
	if s.taken != nil {
		if by, ok := s.taken(s, sc); ok {
			return fmt.Sprintf("the shortcut %s is taken by %s", sc, by)
		}
	}
	return s.heldBy(sc, except)
}

func (s *CommandSet) heldBy(sc string, except int) string {
	for _, o := range s.cmds {
		if o.ID != except && ShortcutShadows(o.Shortcut, sc) {
			return fmt.Sprintf("the shortcut %s is already used by the command %q", sc, o.Name)
		}
	}
	return ""
}

// HeldInSet says which command of this set already holds (or shadows) the normalised shortcut
// sc ("" when none): a binding that refuses such a key outright, as Mudlet does, asks first.
func (s *CommandSet) HeldInSet(sc string) string { return s.heldBy(sc, 0) }

// SetShortcut changes command id's shortcut when owner owns it (owner "" may change any), with
// Add's checks; "" removes it. A clash leaves the command without a shortcut and says why.
func (s *CommandSet) SetShortcut(owner ui.Owner, id int, shortcut string) (notice string, err error) {
	c, ok := s.cmds[id]
	if !ok || (owner != "" && c.Owner != owner) {
		return "", fmt.Errorf("no command %d of yours", id)
	}
	sc, err := ParseShortcut(shortcut)
	if err != nil {
		return "", err
	}
	if sc != "" && (!c.Menu || c.Separator) {
		return "", ErrShortcutToolbar
	}
	if sc != "" {
		if why := s.shortcutClash(sc, id); why != "" {
			notice, sc = why, ""
		}
	}
	c.Shortcut = sc
	s.notify()
	return notice, nil
}

// ownerText names a command's owner for the user: "package <name> in world <world>".
func ownerText(c Command) string {
	who := "your scripts"
	if c.Package != "" {
		who = "package " + c.Package
	}
	if c.World != "" {
		who += " in world " + c.World
	}
	return who
}

// OwnerText is what a front end shows on hover for a command (25 3.6: no item without its owner).
func (c Command) OwnerText() string { return ownerText(c) }

// Get returns a copy of command id.
func (s *CommandSet) Get(id int) (Command, bool) {
	c, ok := s.cmds[id]
	if !ok {
		return Command{}, false
	}
	return *c, true
}

// Update changes command id through f when owner owns it (owner "" is the engine and the user,
// who may change any). It reports whether the command exists and was owner's.
func (s *CommandSet) Update(owner ui.Owner, id int, f func(c *Command)) bool {
	c, ok := s.cmds[id]
	if !ok || (owner != "" && c.Owner != owner) {
		return false
	}
	f(c)
	s.notify()
	return true
}

// Remove deletes command id when owner owns it (owner "" may remove any: the user's remove).
func (s *CommandSet) Remove(owner ui.Owner, id int) bool {
	c, ok := s.cmds[id]
	if !ok || (owner != "" && c.Owner != owner) {
		return false
	}
	delete(s.cmds, id)
	s.notify()
	return true
}

// RemoveOwner deletes every command owner added (the package unloaded).
func (s *CommandSet) RemoveOwner(owner ui.Owner) {
	n := 0
	for id, c := range s.cmds {
		if c.Owner == owner {
			delete(s.cmds, id)
			n++
		}
	}
	if n > 0 {
		s.notify()
	}
}

// List returns the commands shown to the user (not pending), by id.
func (s *CommandSet) List() []Command {
	out := make([]Command, 0, len(s.cmds))
	for _, c := range s.cmds {
		if !c.Pending {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Find returns the shown commands whose name matches q (case-insensitive substring; an id as
// text matches that id), for a command palette.
func (s *CommandSet) Find(q string) []Command {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []Command
	for _, c := range s.List() {
		if q == "" || strings.Contains(strings.ToLower(c.Name), q) || fmt.Sprint(c.ID) == q ||
			strings.Contains(strings.ToLower(c.MenuPath+"/"+c.Name), q) {
			out = append(out, c)
		}
	}
	return out
}

// Run activates command id (a click, the palette, its shortcut): the owner's callback
// "command:<id>:click" is called. A disabled or pending command does nothing.
func (s *CommandSet) Run(id int, session string) error {
	c, ok := s.cmds[id]
	if !ok {
		return fmt.Errorf("no command %d", id)
	}
	if c.Separator {
		return fmt.Errorf("%d is a separator", id)
	}
	if !c.Enabled || c.Pending {
		return fmt.Errorf("the command %q is switched off", c.Name)
	}
	if c.OnRun != nil {
		c.OnRun(session)
		return nil
	}
	if s.callback != nil {
		to := c.Owner
		if c.Sink != "" {
			to = c.Sink
		}
		s.callback(to, ui.Event{Session: session, Callback: fmt.Sprintf("command:%d:click", id)})
	}
	return nil
}

func (s *CommandSet) notify() {
	if s.changed != nil {
		s.changed()
	}
	for _, f := range s.watchers {
		f()
	}
}

// Owned returns owner's commands, pending ones included, by id (a binding's own list).
func (s *CommandSet) Owned(owner ui.Owner) []Command {
	var out []Command
	for _, c := range s.cmds {
		if c.Owner == owner {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Decide is a host's permission decision for adding commands or menu items (perm.UICommands,
// perm.UIMenu, the commands_* policy): perm.Allow, perm.Deny, or perm.Ask, when the host asks the
// user and calls answer later.
type Decide func(answer func(granted bool)) perm.Decision

// AddAsked adds c as Append does, behind decide: Deny refuses (ErrNotAllowed), Ask adds it
// hidden (Pending) until the answer, which shows it or removes it (denied is then called, for
// the log). A nil decide allows.
func (s *CommandSet) AddAsked(c Command, decide Decide, denied func(c Command)) (id int, notice string, err error) {
	d := perm.Allow
	var answered *bool
	if decide != nil {
		d = decide(func(granted bool) {
			if id == 0 {
				answered = &granted
				return
			}
			s.answer(id, granted, denied)
		})
	}
	if d == perm.Deny {
		return 0, "", ErrNotAllowed
	}
	c.Pending = d == perm.Ask
	id, notice, err = s.Append(c)
	if err == nil && answered != nil { // answered inside decide
		s.answer(id, *answered, denied)
	}
	return id, notice, err
}

func (s *CommandSet) answer(id int, granted bool, denied func(Command)) {
	c, ok := s.cmds[id]
	if !ok {
		return
	}
	if granted {
		s.Update("", id, func(c *Command) { c.Pending = false })
		return
	}
	cp := *c
	s.Remove("", id)
	if denied != nil {
		denied(cp)
	}
}

// ErrNotAllowed is AddAsked's refusal.
var ErrNotAllowed = errors.New("not allowed to add commands or menu items (Preferences > Scripting, or /set commands_user, commands_installed, commands_world)")

// Commands is the world's addon commands.
// RenameSession gives the window manager its world's new name (the world was renamed while open):
// trees it mounts and data it sets from now on, and its commands, go by the new name. Move the
// trees it mounted already with ui.Trees.RenameSession, and its world menus with
// Menus.RenameWorld.
func (w *WM) RenameSession(newName string) {
	w.o.Session = newName
	if w.cmds != nil {
		w.cmds.RenameWorld(newName)
	}
}

// Session is the world the window manager belongs to.
func (w *WM) Session() string { return w.o.Session }

func (w *WM) Commands() *CommandSet {
	if w.cmds == nil {
		w.cmds = NewCommandSet(func() {
			if w.o.Events != nil {
				w.o.Events(Event{Kind: "commands"})
			}
		}, func(owner ui.Owner, e ui.Event) {
			if e.Session == "" {
				e.Session = w.o.Session
			}
			if sink := w.o.Trees.Sink(); sink != nil {
				sink.Callback(owner, e)
			}
		})
		w.cmds.SetWorld(w.o.Session) // a world's commands are shown only while it is in front
	}
	return w.cmds
}

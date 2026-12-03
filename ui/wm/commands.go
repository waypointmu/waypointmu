// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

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
}

// Pulse is a toolbar button's attention pulse.
type Pulse struct {
	Color1   string `json:"color1"`
	Color2   string `json:"color2"`
	Interval int    `json:"interval"` // ms
}

// CommandSet is one world's addon commands. Loop-owned.
type CommandSet struct {
	next     int
	cmds     map[int]*Command
	changed  func()
	callback func(owner ui.Owner, e ui.Event)
}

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
)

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
// it). Neither surface set means both.
func (s *CommandSet) Add(c Command) (int, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return 0, ErrNoName
	}
	if !c.Menu && !c.Toolbar {
		c.Menu, c.Toolbar = true, true
	}
	if !c.Menu && c.MenuPath != "" {
		return 0, ErrMenuPathToolbar
	}
	if !c.Menu && c.Shortcut != "" {
		return 0, ErrShortcutToolbar
	}
	if c.Shortcut != "" {
		sc, err := ParseShortcut(c.Shortcut)
		if err != nil {
			return 0, err
		}
		for _, o := range s.cmds {
			if strings.EqualFold(o.Shortcut, sc) {
				return 0, fmt.Errorf("the shortcut %s is already used by the command %q", sc, o.Name)
			}
		}
		c.Shortcut = sc
	}
	s.next++
	c.ID = s.next
	c.Enabled = true
	s.cmds[c.ID] = &c
	s.notify()
	return c.ID, nil
}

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
	if !c.Enabled || c.Pending {
		return fmt.Errorf("the command %q is switched off", c.Name)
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
}

// Commands is the world's addon commands.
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
	}
	return w.cmds
}

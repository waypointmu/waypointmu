// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// Addon commands (Mudlet 5.x addCommand and friends): a package's named commands on the client's
// toolbar, menu and command palette, kept by the world's window manager (wm.CommandSet) so every
// head shows them and the user can see whose they are and remove them. Whether a script may add
// one is Options.CommandPermission (perm.UICommands, per scope). Activating a command raises
// sysCommandClicked with its id, as Mudlet does.
//
// World menus (docs/design/25-package-scope-activation.md 3.4, 3.6): the set is the world's, so a
// command with the menu surface is a ui:menu item under Tools > <world> > <package> and its toolbar
// button a world button, both shown only while the world is in front; one answer of the
// commands_* policy covers both. Inside the world Mudlet's shared model stands (25 3.1: any
// script of the profile may change or remove any of its commands, as in Mudlet, and Mudlet's specs
// rely on it); nothing here reaches the app's menus or another world's. A shortcut another
// command already holds is refused, naming the holder, as Mudlet does; one held outside the world
// (the app's, an app-wide command's, a key binding) is dropped with a warning and the command is
// still added.

// commandSet is the world's addon commands: the window manager's, else the layer's own.
func (m *Layer) commandSet() *wm.CommandSet {
	if m.opts.UI != nil {
		if w := m.opts.UI(); w != nil {
			return w.Commands()
		}
	}
	if m.ownCmds == nil {
		m.ownCmds = wm.NewCommandSet(nil, func(_ ui.Owner, e ui.Event) { m.UIEvent(e) })
		m.ownCmds.SetWorld(m.opts.World)
	}
	return m.ownCmds
}

// commandEvent raises sysCommandClicked for a command's activation.
func (m *Layer) commandEvent(idText, world string) bool {
	id, err := strconv.Atoi(idText)
	if err != nil {
		return false
	}
	if _, ok := m.commandSet().Get(id); !ok {
		return false
	}
	m.raise(world, "sysCommandClicked", glua.LNumber(id))
	return true
}

func (m *Layer) installCommands() {
	m.fn("addCommand", func(L *glua.LState) int {
		t, ok := L.Get(1).(*glua.LTable)
		if !ok {
			return warn(L, false, "addCommand needs a table, e.g. addCommand{name = 'Speech', menuPath = 'Speech'}")
		}
		var wrongField, wrongType string
		field := func(name string) string {
			switch v := t.RawGetString(name).(type) {
			case glua.LString:
				return string(v)
			case glua.LNumber:
				return v.String()
			case *glua.LNilType:
			default:
				if wrongField == "" {
					wrongField, wrongType = name, v.Type().String()
				}
			}
			return ""
		}
		c := wm.Command{Name: field("name"), Icon: field("icon"), Tooltip: field("tooltip"),
			MenuPath: field("menuPath"), Shortcut: field("shortcut")}
		if wrongField != "" {
			return warn(L, false, "%s has to be a string and this one is a %s", wrongField, wrongType)
		}
		if c.Name == "" {
			return warn(L, false, "a command needs a name to show")
		}
		surface := func(s string) bool {
			switch s {
			case "menu":
				c.Menu = true
			case "toolbar":
				c.Toolbar = true
			default:
				return false
			}
			return true
		}
		switch v := t.RawGetString("surfaces").(type) {
		case *glua.LNilType:
		case glua.LString:
			if !surface(string(v)) {
				return warn(L, false, "'%s' is not a surface this client has - use 'menu' or 'toolbar'", string(v))
			}
		case *glua.LTable:
			named := false
			var bad string
			var badType string
			v.ForEach(func(_, x glua.LValue) {
				if bad != "" || badType != "" {
					return
				}
				s, isStr := x.(glua.LString)
				if !isStr {
					if n, isNum := x.(glua.LNumber); isNum {
						s = glua.LString(n.String())
					} else {
						badType = x.Type().String()
						return
					}
				}
				named = true
				if !surface(string(s)) {
					bad = string(s)
				}
			})
			if badType != "" {
				return warn(L, false, "surfaces has to be a list of surface names and this one holds a %s - use surfaces = {'menu', 'toolbar'}", badType)
			}
			if bad != "" {
				return warn(L, false, "'%s' is not a surface this client has - use 'menu' or 'toolbar'", bad)
			}
			if !named {
				return warn(L, false, "surfaces is empty, so there is nowhere to put the command - name 'menu', 'toolbar', or leave surfaces out for both")
			}
		default:
			return warn(L, false, "surfaces has to be a surface name or a list of them, not a %s - use 'menu' or 'toolbar'", v.Type().String())
		}
		owner := m.owner()
		c.Owner, c.Package, c.Sink = ui.Owner(nz(owner, "user")), owner, m.uiOwner()
		decision := perm.Allow
		var set *wm.CommandSet
		var id int
		answer := func(granted bool) {
			if set == nil || id == 0 {
				return
			}
			if granted {
				set.Update("", id, func(c *wm.Command) { c.Pending = false })
			} else {
				set.Remove("", id)
				m.r.Logf(lua.LogInfo, "mudlet", "the command %q of %s was not added: you did not allow it", c.Name, nz(owner, "your scripts"))
			}
		}
		if m.opts.CommandPermission != nil {
			decision = m.opts.CommandPermission(owner, func(granted bool) { answer(granted) })
		}
		if decision == perm.Deny {
			return warn(L, false, "%s may not add commands (Preferences > Scripting, or /set commands_user, commands_installed, commands_world)", nz(owner, "your scripts"))
		}
		c.Pending = decision == perm.Ask
		set = m.commandSet()
		if sc, err := wm.ParseShortcut(c.Shortcut); err == nil && sc != "" {
			if why := set.HeldInSet(sc); why != "" { // Mudlet refuses a key a command of the profile holds
				return warn(L, false, "%s", why)
			}
		}
		n, notice, err := set.Append(c)
		if err != nil {
			return warn(L, false, "%s", err.Error())
		}
		if notice != "" {
			m.r.Logf(lua.LogWarn, "mudlet", "addCommand: %s", notice)
		}
		id = n
		L.Push(glua.LNumber(id))
		return 1
	})
	idArg := func(L *glua.LState, fn string) int {
		return intArg(L, fn, 1, "commandId")
	}
	boolArg := func(L *glua.LState, fn string, n int, what string) bool {
		v, ok := L.Get(n).(glua.LBool)
		if !ok {
			L.RaiseError("%s: bad argument #%d type (%s as boolean expected, got %s!)", fn, n, what, L.Get(n).Type().String())
		}
		return bool(v)
	}
	update := func(fn string, f func(L *glua.LState, c *wm.Command)) {
		m.fn(fn, func(L *glua.LState) int {
			id := idArg(L, fn)
			// arguments are checked before the id is looked up, as Mudlet does
			var apply func(c *wm.Command)
			f(L, nil)
			apply = func(c *wm.Command) { f(L, c) }
			L.Push(glua.LBool(m.commandSet().Update("", id, apply)))
			return 1
		})
	}
	m.fn("removeCommand", func(L *glua.LState) int {
		L.Push(glua.LBool(m.commandSet().Remove("", idArg(L, "removeCommand"))))
		return 1
	})
	update("enableCommand", func(L *glua.LState, c *wm.Command) {
		if c != nil {
			c.Enabled = true
		}
	})
	update("disableCommand", func(L *glua.LState, c *wm.Command) {
		if c != nil {
			c.Enabled = false
		}
	})
	update("setCommandChecked", func(L *glua.LState, c *wm.Command) {
		v := boolArg(L, "setCommandChecked", 2, "checked")
		if c != nil {
			c.Checked = v
		}
	})
	update("setCommandPinned", func(L *glua.LState, c *wm.Command) {
		v := boolArg(L, "setCommandPinned", 2, "pinned")
		if c != nil {
			c.Pinned = v
		}
	})
	update("setCommandIcon", func(L *glua.LState, c *wm.Command) {
		v := strArg(L, "setCommandIcon", 2, "icon")
		if c != nil {
			c.Icon = v
		}
	})
	update("setCommandTooltip", func(L *glua.LState, c *wm.Command) {
		v := strArg(L, "setCommandTooltip", 2, "tooltip")
		if c != nil {
			c.Tooltip = v
		}
	})
	m.fn("setCommandPulse", func(L *glua.LState) int {
		id := idArg(L, "setCommandPulse")
		on := boolArg(L, "setCommandPulse", 2, "enabled")
		p := wm.Pulse{Color1: "#ff4444", Color2: "#cc0000", Interval: 500}
		if L.GetTop() >= 3 && L.Get(3) != glua.LNil {
			p.Color1 = strArg(L, "setCommandPulse", 3, "color1")
		}
		if L.GetTop() >= 4 && L.Get(4) != glua.LNil {
			p.Color2 = strArg(L, "setCommandPulse", 4, "color2")
		}
		if L.GetTop() >= 5 && L.Get(5) != glua.LNil {
			p.Interval = intArg(L, "setCommandPulse", 5, "interval")
			if p.Interval < 1 {
				return warn(L, false, "interval must be greater than zero, got %d", p.Interval)
			}
		}
		for _, col := range []string{p.Color1, p.Color2} {
			if _, ok := qss.ParseColor(col); !ok {
				return warn(L, false, "'%s' is not a colour - use a name like 'red' or a '#rrggbb' value", col)
			}
		}
		set := m.commandSet()
		c, ok := set.Get(id)
		if !ok {
			L.Push(glua.LFalse)
			return 1
		}
		if !c.Toolbar {
			return warn(L, false, "the command %d has no toolbar button to pulse", id)
		}
		set.Update("", id, func(c *wm.Command) {
			if on {
				c.Pulse = &p
			} else {
				c.Pulse = nil
			}
		})
		L.Push(glua.LTrue)
		return 1
	})
}

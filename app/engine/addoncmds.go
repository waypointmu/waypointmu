// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// Addon commands (waypointmu 16-standard-library.md 4.8, 06 "Addon commands"): the named commands a
// world's scripts and packages add (Mudlet 5.x's addCommand family), kept by the world's window
// manager (wm.CommandSet). The window draws them as a toolbar strip (AddonCommands, the
// "addon-commands" event) and runs or removes them (RunAddonCommand, RemoveAddonCommand). Who may add
// them is a setting per scope, allow / ask / deny (Preferences > Scripting > Addon commands; TF
// variables commands_user, commands_installed, commands_world; a saved world may override each):
// ask goes through the permission prompt (perm.UICommands).

import (
	"strings"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// AddonCommand is one command as the window shows it.
type AddonCommand struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Package  string `json:"package"` // who added it ("" for the player's own scripts)
	Icon     string `json:"icon,omitempty"`
	Tooltip  string `json:"tooltip,omitempty"`
	MenuPath string `json:"menuPath,omitempty"`
	Shortcut string `json:"shortcut,omitempty"`
	Menu     bool   `json:"menu"`
	Toolbar  bool   `json:"toolbar"`
	Enabled  bool   `json:"enabled"`
	Checked  bool   `json:"checked,omitempty"`
	Pinned   bool   `json:"pinned,omitempty"`
	Pulse    bool   `json:"pulse,omitempty"`
}

// commandScopes are the settings' scopes, in the order Preferences shows them.
var commandScopes = []perm.CommandScope{perm.ScopeUser, perm.ScopeInstalled, perm.ScopeWorld}

// commandPolicy is a scope's decision for world: the saved world's own, else the TF variable,
// else the default.
func (e *Engine) commandPolicy(world string, scope perm.CommandScope) perm.Decision {
	if m, ok := e.mud.worldModes[world]; ok {
		if v := strings.TrimSpace(m.Commands[scope.String()]); v != "" {
			if d, err := perm.ParseDecision(v); err == nil {
				return d
			}
		}
	}
	if d, err := perm.ParseDecision(e.in.Var(scope.Setting())); err == nil {
		return d
	}
	return scope.Default()
}

// principal is who a runtime owner of world is, from its activation (waypointmu 25 3.5, phase F:
// mpkg.Manager.Principal): a package in a world's context is a world package of that world
// (pushed when a game delivered it); in the global context ("" world) a package the user made
// client-wide and approved is a client extension; anything else is the player's own scripts.
func (e *Engine) principal(world, owner string) perm.Principal {
	return e.pkgManager().Principal(world, owner)
}

// reflectPermission is the Mudlet layer's Options.ReflectPermission for world: while
// lua_debug_reflection is "ask", whether owner may use Lua's debug reflection functions (the
// per-package grant lua:reflect, asked through the permission prompt; the player's own scripts are
// allowed).
func (e *Engine) reflectPermission(world string) func(owner string, answer func(bool)) perm.Decision {
	return func(owner string, answer func(bool)) perm.Decision {
		pm := e.scr().pm
		p := e.principal(world, owner)
		d := pm.ReflectDecision(p, core.ReflectionAsk)
		if d == perm.Ask {
			pm.RequestReflect(p, core.ReflectionAsk, "use Lua's debug reflection functions, which can read other packages' variables", answer)
		}
		return d
	}
}

// commandPermission is the Mudlet layer's Options.CommandPermission for world.
func (e *Engine) commandPermission(world string) func(owner string, answer func(bool)) perm.Decision {
	return func(owner string, answer func(bool)) perm.Decision {
		p := e.principal(world, owner)
		scope := perm.ScopeOf(p)
		policy := e.commandPolicy(world, scope)
		pm := e.scr().pm
		if pm == nil {
			if policy == perm.Ask {
				return perm.Deny
			}
			return policy
		}
		d := pm.CommandDecision(p, scope, policy)
		if d != perm.Ask {
			return d
		}
		pm.RequestCommands(p, scope, policy, "add commands to the toolbar and menu", answer)
		return perm.Ask
	}
}

// commandSet is world's addon commands; nil when it has no window manager.
func (e *Engine) commandSet(world string) *wm.CommandSet {
	if m := e.wmFor(world); m != nil {
		return m.Commands()
	}
	return nil
}

// AddonCommands lists world's addon commands (the window's toolbar strip).
func (e *Engine) AddonCommands(world string) []AddonCommand {
	var out []AddonCommand
	_ = e.Do(func() {
		set := e.commandSet(world)
		if set == nil {
			return
		}
		for _, c := range set.List() {
			out = append(out, AddonCommand{ID: c.ID, Name: c.Name, Package: strings.TrimPrefix(c.Package, "pkg:"), Icon: c.Icon,
				Tooltip: c.Tooltip, MenuPath: c.MenuPath, Shortcut: c.Shortcut, Menu: c.Menu, Toolbar: c.Toolbar,
				Enabled: c.Enabled, Checked: c.Checked, Pinned: c.Pinned, Pulse: c.Pulse != nil})
		}
	})
	return out
}

// RunAddonCommand runs one of world's commands (a click on its button).
func (e *Engine) RunAddonCommand(world string, id int) error {
	var err error
	_ = e.Do(func() {
		if set := e.commandSet(world); set != nil {
			err = set.Run(id, world)
		}
	})
	return err
}

// RemoveAddonCommand removes one of world's commands, whoever added it (the player's remove).
func (e *Engine) RemoveAddonCommand(world string, id int) bool {
	ok := false
	_ = e.Do(func() {
		if set := e.commandSet(world); set != nil {
			ok = set.Remove("", id)
		}
	})
	return ok
}

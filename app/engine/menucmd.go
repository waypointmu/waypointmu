// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// menucmd.go: /wpmu_menu, the player's own menu items from TF script (a startup file, ~/.wpmu/clientrc).
// The items are the app-wide ones a client-level extension's wpmu.ui.menu.add makes (menus.go): the
// same registry, drawn by the native menu and the in-window menu bar, owned by "user". They last
// until the client quits, so the startup file adds them at every start.
//
//	/wpmu_menu add [-s<shortcut>] <Menu/Item> = <command>
//	/wpmu_menu del <Menu/Item>
//	/wpmu_menu list
//
// An item goes in Tools when its path starts with "Tools/" (or has no menu at all: "Tools/Item" and
// "Item" are the same); "File/Item" goes in a menu of that title (a menu of the client's own gets the
// item after a separator, a new title becomes a menu before Window).
// Clicking it runs the command as the player's own line in the world in front. Adding an item that
// is already there (the same path) replaces it, so loading the startup file again is harmless. The
// shortcut follows the rules of a script's menu item (it may not shadow the app's own keys).

import (
	"strings"

	"github.com/waypointmu/gtfparser"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

const menuUsage = "% Usage: /wpmu_menu add [-s<shortcut>] <Menu/Item> = <command> | del <Menu/Item> | list"

// userMenuOwner owns the items this command adds.
const userMenuOwner = ui.Owner("user")

func (e *Engine) installMenuCommand() {
	e.in.RegisterCommand("wpmu_menu", func(_ *gtfparser.Interp, args string) gtfparser.Value {
		if e.wpmuMenu(strings.TrimSpace(args)) {
			return gtfparser.Int(1)
		}
		return gtfparser.Int(0)
	})
}

// toolsPath is path with a leading "Tools/" taken off: an item of the Tools menu has no menu path.
func toolsPath(path string) string {
	if head, rest, ok := strings.Cut(path, "/"); ok && strings.EqualFold(strings.TrimSpace(head), "Tools") {
		return strings.TrimSpace(rest)
	}
	return path
}

// itemPath is the "Menu/Item" an app item shows as.
func itemPath(c wm.Command) string {
	if c.MenuPath == "" {
		return c.Name
	}
	return c.MenuPath + "/" + c.Name
}

func (e *Engine) wpmuMenu(args string) bool {
	sub, rest, _ := strings.Cut(args, " ")
	rest = strings.TrimSpace(rest)
	tg, ok := e.menuTargetFor("", e.principal("", string(userMenuOwner)), userMenuOwner)
	if !ok {
		e.echo("% /wpmu_menu: menus are not available here")
		return false
	}
	switch strings.ToLower(sub) {
	case "add":
		return e.menuAdd(tg, rest)
	case "del", "delete", "remove":
		if rest == "" {
			e.echo(menuUsage)
			return false
		}
		if e.menuRemove(tg.Set, toolsPath(strings.Trim(rest, "/ "))) == 0 {
			e.echo("% /wpmu_menu: no item " + rest + " (/wpmu_menu list)")
			return false
		}
		return true
	case "list":
		items := tg.Set.Owned(userMenuOwner)
		if len(items) == 0 {
			e.echo("% No menu items of yours.")
		}
		for _, c := range items {
			e.echo("% " + itemPath(c))
		}
		return true
	}
	e.echo(menuUsage)
	return false
}

func (e *Engine) menuAdd(tg wm.MenuTarget, rest string) bool {
	shortcut := ""
	if strings.HasPrefix(rest, "-s") {
		var f string
		f, rest, _ = strings.Cut(rest, " ")
		shortcut = strings.TrimPrefix(f, "-s")
	}
	path, command, found := strings.Cut(rest, "=")
	path, command = toolsPath(strings.Trim(strings.TrimSpace(path), "/ ")), strings.TrimSpace(command)
	if !found || path == "" || command == "" {
		e.echo(menuUsage)
		return false
	}
	c := wm.Command{Menu: true, Shortcut: shortcut, Owner: tg.Owner, Package: tg.Package}
	if i := strings.LastIndex(path, "/"); i >= 0 {
		c.MenuPath, c.Name = strings.TrimSpace(path[:i]), strings.TrimSpace(path[i+1:])
	} else {
		c.Name = path
	}
	if c.Name == "" {
		e.echo(menuUsage)
		return false
	}
	// a line run again replaces the item it made before
	e.menuRemove(tg.Set, path)
	c.OnRun = func(session string) { go e.ExecPlayer(session, command) }
	_, notice, err := tg.Set.AddAsked(c, tg.Decide, func(c wm.Command) {
		e.echo("% The menu item " + c.Name + " was not added: you did not allow it.")
	})
	if err != nil {
		e.echo("% /wpmu_menu: " + err.Error())
		return false
	}
	if notice != "" {
		e.echo("% /wpmu_menu: " + notice)
	}
	return true
}

// menuRemove removes the player's items at path, and reports how many.
func (e *Engine) menuRemove(set *wm.CommandSet, path string) int {
	n := 0
	for _, c := range set.Owned(userMenuOwner) {
		if strings.EqualFold(itemPath(c), path) && set.Remove(userMenuOwner, c.ID) {
			n++
		}
	}
	return n
}

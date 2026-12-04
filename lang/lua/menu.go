// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// wpmu.ui.menu (docs/design/25-package-scope-activation.md 3.6, 6.2): a script's menu items. A
// world package's go under Tools > <world> > <package> (or, with top, the world's own top-level
// menu) and are shown only while the world is in front; a client-level package's are app menus.
// Append-only: a script names only the items it added. Whether it may add any is the host's
// decision (ui:menu under the commands_* policy, or ui:client for app menus): while the user has
// not answered the items exist but are hidden; refused, they are removed and the log says so.
//
//	id [, notice] = wpmu.ui.menu.add{path = "Map/Show map", fn = f, shortcut = "Ctrl+Shift+M",
//	                                 top = "Achaea tools", tooltip = "...", icon = "...",
//	                                 checked = false, separator = false}
//	ok [, msg]    = wpmu.ui.menu.update(id, {name =, tooltip =, icon =, checked =, enabled =, shortcut =})
//	ok            = wpmu.ui.menu.remove(id)
//	items         = wpmu.ui.menu.list()     -- its own: {id, name, path, top, shortcut, checked, enabled, pending}
//
// A separator's path is the menu it goes in. A shortcut that clashes with the app's, an app-wide
// command's, another command's or a key binding is dropped: add still returns the id, and the
// notice says why.

// MenuHost is the optional part of the Host behind wpmu.ui.menu. A host without it gives scripts
// a wpmu.ui.menu that reports "not available".
type MenuHost interface {
	// MenuTarget is where owner's (a script or package name) items in world go; false when the
	// client has no menus for it.
	MenuTarget(world, owner string) (wm.MenuTarget, bool)
}

// menuRef is an item a script added, removed when the script is unloaded or the state reset.
type menuRef struct {
	owner string
	set   *wm.CommandSet
	ui    ui.Owner
	id    int
}

// removeMenus removes the items owner added ("" every script's).
func (r *Runtime) removeMenus(owner string) {
	kept := r.menus[:0]
	for _, m := range r.menus {
		if owner != "" && m.owner != owner {
			kept = append(kept, m)
			continue
		}
		m.set.Remove(m.ui, m.id)
	}
	r.menus = kept
}

func (r *Runtime) menuTarget(so *scriptEnv) (wm.MenuTarget, string, bool) {
	mh, ok := r.host.(MenuHost)
	if !ok {
		return wm.MenuTarget{}, "menus are not available in this client", false
	}
	t, ok := mh.MenuTarget(r.cur.world, so.name)
	if !ok || t.Set == nil {
		return wm.MenuTarget{}, "menus are not available here", false
	}
	return t, "", true
}

// menuTable is wpmu.ui.menu.
func (r *Runtime) menuTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 4)
	fail := func(L *glua.LState, msg string) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(msg))
		return 2
	}
	t.RawSetString("add", L.NewFunction(func(L *glua.LState) int {
		spec := L.CheckTable(1)
		str := func(k string) string {
			if v, ok := spec.RawGetString(k).(glua.LString); ok {
				return string(v)
			}
			return ""
		}
		path := strings.Trim(str("path"), "/ ")
		c := wm.Command{Shortcut: str("shortcut"), Top: str("top"), Tooltip: str("tooltip"), Icon: str("icon"), Menu: true,
			Separator: glua.LVAsBool(spec.RawGetString("separator")), Checked: glua.LVAsBool(spec.RawGetString("checked"))}
		if c.Separator {
			c.MenuPath = path
		} else {
			if i := strings.LastIndex(path, "/"); i >= 0 {
				c.MenuPath, c.Name = strings.TrimSpace(path[:i]), strings.TrimSpace(path[i+1:])
			} else {
				c.Name = path
			}
			if n := str("name"); n != "" && c.Name == "" {
				c.Name = n
			}
		}
		fn, _ := spec.RawGetString("fn").(*glua.LFunction)
		if fn == nil && !c.Separator {
			L.ArgError(1, "wpmu.ui.menu.add: fn (the function the item runs) is required")
		}
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		tg, why, ok := r.menuTarget(so)
		if !ok {
			return fail(L, why)
		}
		c.Owner, c.Package = tg.Owner, tg.Package
		owner, world, gen := so.name, r.cur.world, r.gen
		if fn != nil {
			// it runs as a handler of its world; an app menu item (or one added outside a world's
			// call) runs in the world in front
			c.OnRun = func(session string) {
				w := world
				if w == "" {
					w = session
				}
				r.host.Schedule(0, func() {
					if r.gen == gen && !r.closed {
						_, _ = r.Call(CallHandler, owner, w, fn)
					}
				})
			}
		}
		id, notice, err := tg.Set.AddAsked(c, tg.Decide, func(c wm.Command) {
			r.logf(LogInfo, owner, "the menu item %q was not added: you did not allow %s to add menu items", c.Name, owner)
		})
		if err != nil {
			return fail(L, err.Error())
		}
		r.menus = append(r.menus, menuRef{owner: owner, set: tg.Set, ui: tg.Owner, id: id})
		L.Push(glua.LNumber(id))
		if notice != "" {
			r.logf(LogWarn, owner, "wpmu.ui.menu.add: %s", notice)
			L.Push(glua.LString(notice))
			return 2
		}
		return 1
	}))
	t.RawSetString("update", L.NewFunction(func(L *glua.LState) int {
		id := L.CheckInt(1)
		patch := L.CheckTable(2)
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		tg, why, ok := r.menuTarget(so)
		if !ok {
			return fail(L, why)
		}
		if _, ok := tg.Set.Get(id); !ok || !tg.Set.Update(tg.Owner, id, func(c *wm.Command) {
			if v, ok := patch.RawGetString("name").(glua.LString); ok && !c.Separator && strings.TrimSpace(string(v)) != "" {
				c.Name = strings.TrimSpace(string(v))
			}
			if v, ok := patch.RawGetString("tooltip").(glua.LString); ok {
				c.Tooltip = string(v)
			}
			if v, ok := patch.RawGetString("icon").(glua.LString); ok {
				c.Icon = string(v)
			}
			if v, ok := patch.RawGetString("checked").(glua.LBool); ok {
				c.Checked = bool(v)
			}
			if v, ok := patch.RawGetString("enabled").(glua.LBool); ok && !c.Separator {
				c.Enabled = bool(v)
			}
		}) {
			return fail(L, "no menu item of yours with that id")
		}
		if v, ok := patch.RawGetString("shortcut").(glua.LString); ok {
			notice, err := tg.Set.SetShortcut(tg.Owner, id, string(v))
			if err != nil {
				return fail(L, err.Error())
			}
			if notice != "" {
				L.Push(glua.LTrue)
				L.Push(glua.LString(notice))
				return 2
			}
		}
		L.Push(glua.LTrue)
		return 1
	}))
	t.RawSetString("remove", L.NewFunction(func(L *glua.LState) int {
		id := L.CheckInt(1)
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		tg, _, ok := r.menuTarget(so)
		L.Push(glua.LBool(ok && tg.Set.Remove(tg.Owner, id)))
		return 1
	}))
	t.RawSetString("list", L.NewFunction(func(L *glua.LState) int {
		out := L.NewTable()
		tg, _, ok := r.menuTarget(so)
		if !ok {
			L.Push(out)
			return 1
		}
		for _, c := range tg.Set.Owned(tg.Owner) {
			e := L.CreateTable(0, 9)
			e.RawSetString("id", glua.LNumber(c.ID))
			e.RawSetString("name", glua.LString(c.Name))
			e.RawSetString("path", glua.LString(c.MenuPath))
			e.RawSetString("top", glua.LString(c.Top))
			e.RawSetString("shortcut", glua.LString(c.Shortcut))
			e.RawSetString("checked", glua.LBool(c.Checked))
			e.RawSetString("enabled", glua.LBool(c.Enabled))
			e.RawSetString("pending", glua.LBool(c.Pending))
			e.RawSetString("separator", glua.LBool(c.Separator))
			out.Append(e)
		}
		L.Push(out)
		return 1
	}))
	return t
}

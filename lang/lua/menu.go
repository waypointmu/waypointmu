// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"

	"github.com/waypointmu/waypointmu/ui/wm"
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

func (r *Runtime) menuTarget(so *scriptEnv) (wm.MenuTarget, error) {
	mh, ok := r.host.(MenuHost)
	if !ok {
		return wm.MenuTarget{}, errors.New("menus are not available in this client")
	}
	t, ok := mh.MenuTarget(r.cur.world, so.name)
	if !ok || t.Set == nil {
		return wm.MenuTarget{}, errors.New("menus are not available here")
	}
	return t, nil
}

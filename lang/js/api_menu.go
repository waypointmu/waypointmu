// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.menu (docs/design/25-package-scope-activation.md 3.6, 6.2): a package's menu items. A
// world package's go under Tools > <world> > <package> (or, with top, its world's own top-level
// menu) and are shown only while the world is in front; a client-level extension's are app menus
// (ui:client). Append-only: a package names only the items it added.
//
//	const {id, notice} = wpmu.ui.menu.add({path: "Map/Show map", onClick, shortcut, top, tooltip, icon, checked, separator})
//	wpmu.ui.menu.update(id, {name, tooltip, icon, checked, enabled, shortcut}) // -> {ok, notice}
//	wpmu.ui.menu.remove(id)                                                   // -> boolean
//	wpmu.ui.menu.list()                                                       // -> its own items
//
// Where items go and whether they may is Options.MenuTarget's; without it a world package's go to
// its world's window manager under the commands_* policy's default (ask, through Options.Perm),
// and an extension has no app menus.

// menuTarget is where the realm's items go.
func (r *Realm) menuTarget() (wm.MenuTarget, error) {
	o := r.rt.rs.o
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	if o.MenuTarget != nil {
		t, ok := o.MenuTarget(r.rt.world, p)
		if !ok || t.Set == nil {
			return wm.MenuTarget{}, errors.New("menus are not available here")
		}
		return t, nil
	}
	if r.owner.Kind == perm.Extension {
		return wm.MenuTarget{}, errors.New("app menus are not available in this client")
	}
	m := r.wm()
	if m == nil {
		return wm.MenuTarget{}, errors.New("menus are not available in this client")
	}
	t := wm.MenuTarget{Set: m.Commands(), Owner: r.uiOwner(), Package: r.id}
	if pm := o.Perm; pm != nil {
		policy := perm.ScopeOf(p).Default()
		t.Decide = func(answer func(bool)) perm.Decision {
			d := pm.MenuDecision(p, policy)
			if d == perm.Ask {
				pm.RequestMenu(p, policy, "add menu items under Tools > "+r.rt.world, answer)
			}
			return d
		}
	}
	return t, nil
}

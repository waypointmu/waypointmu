// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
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
var menuAPI = []APIEntry{
	{"ui.menu.add", Sync, []string{"spec"}},
	{"ui.menu.update", Sync, []string{"id", "patch"}},
	{"ui.menu.remove", Sync, []string{"id"}},
	{"ui.menu.list", Sync, nil},
}

type menuSpec struct {
	Path      string          `json:"path"`
	Name      string          `json:"name"`
	OnClick   json.RawMessage `json:"onClick"`
	Shortcut  string          `json:"shortcut"`
	Top       string          `json:"top"`
	Tooltip   string          `json:"tooltip"`
	Icon      string          `json:"icon"`
	Checked   bool            `json:"checked"`
	Separator bool            `json:"separator"`
}

type menuPatch struct {
	Name     *string `json:"name"`
	Tooltip  *string `json:"tooltip"`
	Icon     *string `json:"icon"`
	Checked  *bool   `json:"checked"`
	Enabled  *bool   `json:"enabled"`
	Shortcut *string `json:"shortcut"`
}

// menuItem is one item a realm added, removed with the realm.
type menuItem struct {
	set *wm.CommandSet
	id  int
}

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

func init() {
	API = append(API, menuAPI...)
	fns := map[string]syncFn{
		"ui.menu.add": func(r *Realm, a args) (any, error) {
			var s menuSpec
			if len(a) < 1 || json.Unmarshal(a[0], &s) != nil {
				return nil, errors.New("add(spec): spec must be an object {path, onClick, shortcut, top}")
			}
			path := strings.Trim(s.Path, "/ ")
			c := wm.Command{Shortcut: s.Shortcut, Top: s.Top, Tooltip: s.Tooltip, Icon: s.Icon, Checked: s.Checked,
				Separator: s.Separator, Menu: true}
			if c.Separator {
				c.MenuPath = path
			} else {
				if i := strings.LastIndex(path, "/"); i >= 0 {
					c.MenuPath, c.Name = strings.TrimSpace(path[:i]), strings.TrimSpace(path[i+1:])
				} else {
					c.Name = path
				}
				if c.Name == "" {
					c.Name = strings.TrimSpace(s.Name)
				}
			}
			var cb int
			if !c.Separator {
				var err error
				if cb, err = (args{s.OnClick}).cb(0); err != nil {
					return nil, errors.New("add(spec): onClick must be a function")
				}
			}
			t, err := r.menuTarget()
			if err != nil {
				return nil, err
			}
			if r.owner.Kind == perm.Extension && t.Set.World() == "" {
				if err := r.check(perm.UIClient); err != nil { // app menus: declared ui:client
					return nil, err
				}
			}
			c.Owner, c.Package = t.Owner, t.Package
			if cb != 0 {
				name := c.Name
				o := r.rt.rs.o
				c.OnRun = func(string) {
					o.Loop.Post(o.Src, func() {
						if !r.closed {
							_, _ = r.fire(callHandler, "menu "+name, cb)
						}
					})
				}
			}
			id, notice, err := t.Set.AddAsked(c, t.Decide, func(c wm.Command) {
				r.rt.rs.logf("info", r.id, "the menu item %q was not added: you did not allow %s to add menu items", c.Name, r.id)
			})
			if err != nil {
				return nil, err
			}
			r.menus = append(r.menus, menuItem{set: t.Set, id: id})
			if notice != "" {
				r.rt.rs.logf("warn", r.id, "wpmu.ui.menu.add: %s", notice)
			}
			return map[string]any{"id": id, "notice": notice}, nil
		},
		"ui.menu.update": func(r *Realm, a args) (any, error) {
			id := int(a.num(0))
			var p menuPatch
			if len(a) < 2 || json.Unmarshal(a[1], &p) != nil {
				return nil, errors.New("update(id, patch): patch must be an object")
			}
			t, err := r.menuTarget()
			if err != nil {
				return nil, err
			}
			if !t.Set.Update(t.Owner, id, func(c *wm.Command) {
				if p.Name != nil && strings.TrimSpace(*p.Name) != "" && !c.Separator {
					c.Name = strings.TrimSpace(*p.Name)
				}
				if p.Tooltip != nil {
					c.Tooltip = *p.Tooltip
				}
				if p.Icon != nil {
					c.Icon = *p.Icon
				}
				if p.Checked != nil {
					c.Checked = *p.Checked
				}
				if p.Enabled != nil && !c.Separator {
					c.Enabled = *p.Enabled
				}
			}) {
				return nil, fmt.Errorf("no menu item %d of yours", id)
			}
			notice := ""
			if p.Shortcut != nil {
				if notice, err = t.Set.SetShortcut(t.Owner, id, *p.Shortcut); err != nil {
					return nil, err
				}
			}
			return map[string]any{"ok": true, "notice": notice}, nil
		},
		"ui.menu.remove": func(r *Realm, a args) (any, error) {
			t, err := r.menuTarget()
			if err != nil {
				return false, nil
			}
			return t.Set.Remove(t.Owner, int(a.num(0))), nil
		},
		"ui.menu.list": func(r *Realm, _ args) (any, error) {
			t, err := r.menuTarget()
			if err != nil {
				return []wm.Command{}, nil
			}
			out := t.Set.Owned(t.Owner)
			if out == nil {
				out = []wm.Command{}
			}
			return out, nil
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
}

// removeMenus removes the realm's menu items (teardown).
func (r *Realm) removeMenus() {
	for _, m := range r.menus {
		m.set.Remove("", m.id)
	}
	r.menus = nil
}

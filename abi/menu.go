// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.menu (docs/design/25-package-scope-activation.md 3.6, 6.2): a package's menu items. A
// world package's go under Tools > <world> > <package> (or, with top, its world's own top-level
// menu) and are shown only while the world is in front; a client-level extension's are app menus
// (ui:client). Append-only: a script names only the items it added. Whether it may add any is the
// host's decision (ui:menu under the commands_* policy, or ui:client for app menus): while the
// player has not answered the items exist but are hidden; refused, they are removed and the log
// says so. The engines give the caller's target through Hosts.MenuTarget.
func menuTarget(c Ctx) (wm.MenuTarget, error) {
	f := c.Hosts().MenuTarget
	if f == nil {
		return wm.MenuTarget{}, errors.New("menus are not available in this client")
	}
	return f()
}

func init() {
	Register(
		&Entry{Path: "ui.menu.add", Kind: Sync, Family: FamSubscription, Params: []Param{{Name: "spec", Type: "object"}}, Result: "object", Effects: true, Tier: Shaped, Shapes: []string{"options", "callback"},
			PermDoc: "ui:menu for world menus, ui:client for app menus",
			Doc:     "Adds a menu item: spec {path: \"Map/Show map\", onClick (Lua: fn), shortcut, top, tooltip, icon, checked, separator}. A world package's items go under Tools > <world> > <package> (with top, the world's own top-level menu) and show while the world is in front; a client-level extension's are app menus. A separator's path is the menu it goes in. A shortcut that clashes with the app's, an app-wide command's, another command's or a key binding is dropped: add still returns the id, and the notice says why. Answers {id, notice}.",
			Handler: func(c Ctx, a Args) (any, error) {
				s, ok := a.at(0).(map[string]any)
				if !ok {
					return nil, errors.New("add(spec): spec must be an object {path, onClick, shortcut, top}")
				}
				path := strings.Trim(mapStr(s, "path"), "/ ")
				cmd := wm.Command{Shortcut: mapStr(s, "shortcut"), Top: mapStr(s, "top"), Tooltip: mapStr(s, "tooltip"), Icon: mapStr(s, "icon"), Menu: true}
				cmd.Checked, _ = s["checked"].(bool)
				cmd.Separator, _ = s["separator"].(bool)
				if cmd.Separator {
					cmd.MenuPath = path
				} else {
					if i := strings.LastIndex(path, "/"); i >= 0 {
						cmd.MenuPath, cmd.Name = strings.TrimSpace(path[:i]), strings.TrimSpace(path[i+1:])
					} else {
						cmd.Name = path
					}
					if cmd.Name == "" {
						cmd.Name = strings.TrimSpace(mapStr(s, "name"))
					}
				}
				fn, _ := s["onClick"].(Func)
				if fn == nil {
					fn, _ = s["fn"].(Func)
				}
				if fn == nil && !cmd.Separator {
					return nil, &ArgError{Arg: 0, Msg: "add(spec): onClick (the function the item runs) is required"}
				}
				t, err := menuTarget(c)
				if err != nil {
					return nil, err
				}
				if c.ClientLevel() && t.Set.World() == "" {
					if err := c.Check("ui:client"); err != nil { // app menus: declared ui:client
						return nil, err
					}
				}
				cmd.Owner, cmd.Package = t.Owner, t.Package
				if fn != nil {
					// it runs as a handler of its script; an app menu item runs in the world in front
					cmd.OnRun = func(session string) {
						c.Post(func() {
							if !c.Active() {
								return
							}
							if wf, ok := fn.(WorldFunc); ok && session != "" {
								_, _ = wf.CallIn(session)
								return
							}
							_, _ = fn.Call()
						})
					}
				}
				owner := c.Owner()
				id, notice, err := t.Set.AddAsked(cmd, t.Decide, func(cmd wm.Command) {
					c.Log("info", fmt.Sprintf("the menu item %q was not added: you did not allow %s to add menu items", cmd.Name, strings.TrimPrefix(owner, "pkg:")))
				})
				if err != nil {
					return nil, err
				}
				set := t.Set
				c.OnClose(func() { set.Remove("", id) })
				if notice != "" {
					c.Log("warn", "wpmu.ui.menu.add: "+notice)
				}
				return map[string]any{"id": id, "notice": notice}, nil
			}},
		&Entry{Path: "ui.menu.update", Kind: Sync, Params: []Param{{Name: "id", Type: "number"}, {Name: "patch", Type: "object"}}, Result: "object", Effects: true,
			PermDoc: "ui:menu for world menus, ui:client for app menus",
			Doc:     "Changes a menu item of yours: patch {name, tooltip, icon, checked, enabled, shortcut}. Answers {ok, notice}.",
			Handler: func(c Ctx, a Args) (any, error) {
				id := int(a.Num(0))
				p, ok := a.at(1).(map[string]any)
				if !ok {
					return nil, errors.New("update(id, patch): patch must be an object")
				}
				t, err := menuTarget(c)
				if err != nil {
					return nil, err
				}
				if !t.Set.Update(t.Owner, id, func(cmd *wm.Command) {
					if v, ok := p["name"].(string); ok && strings.TrimSpace(v) != "" && !cmd.Separator {
						cmd.Name = strings.TrimSpace(v)
					}
					if v, ok := p["tooltip"].(string); ok {
						cmd.Tooltip = v
					}
					if v, ok := p["icon"].(string); ok {
						cmd.Icon = v
					}
					if v, ok := p["checked"].(bool); ok {
						cmd.Checked = v
					}
					if v, ok := p["enabled"].(bool); ok && !cmd.Separator {
						cmd.Enabled = v
					}
				}) {
					return nil, fmt.Errorf("no menu item %d of yours", id)
				}
				notice := ""
				if v, ok := p["shortcut"].(string); ok {
					if notice, err = t.Set.SetShortcut(t.Owner, id, v); err != nil {
						return nil, err
					}
				}
				return map[string]any{"ok": true, "notice": notice}, nil
			}},
		&Entry{Path: "ui.menu.remove", Kind: Sync, Params: []Param{{Name: "id", Type: "number"}}, Result: "boolean", Effects: true,
			PermDoc: "ui:menu for world menus, ui:client for app menus",
			Doc:     "Removes a menu item of yours; true when it existed.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := menuTarget(c)
				if err != nil {
					return false, nil
				}
				return t.Set.Remove(t.Owner, int(a.Num(0))), nil
			}},
		&Entry{Path: "ui.menu.list", Kind: Sync, Result: "array",
			PermDoc: "ui:menu for world menus, ui:client for app menus",
			Doc:     "Lists the menu items you added.",
			Handler: func(c Ctx, _ Args) (any, error) {
				t, err := menuTarget(c)
				if err != nil {
					return []wm.Command{}, nil
				}
				out := t.Set.Owned(t.Owner)
				if out == nil {
					out = []wm.Command{}
				}
				return out, nil
			}},
		&Entry{Path: "ui.panels", Kind: Sync, Result: "array",
			PermDoc: "none (needs window manager)",
			Doc:     "Lists the panels of the world as the primary head shows them.",
			Handler: func(c Ctx, _ Args) (any, error) {
				f := c.Hosts().Panels
				if f == nil {
					return []any{}, nil
				}
				return f()
			}},
	)
}

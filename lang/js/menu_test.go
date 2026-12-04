// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

func newMenuRig(t *testing.T, mod func(*Options)) (*rig, *wm.Menus) {
	t.Helper()
	menus := wm.NewMenus(nil)
	wms := map[string]*wm.WM{}
	for _, w := range []string{"achaea", "nexus"} {
		m, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: w})
		if err != nil {
			t.Fatal(err)
		}
		wms[w] = m
		menus.Attach(w, m.Commands())
	}
	g := newRig(t, func(o *Options) {
		o.WM = func(world string) *wm.WM { return wms[world] }
		if mod != nil {
			mod(o)
		}
	})
	return g, menus
}

// TestJSMenu: wpmu.ui.menu adds world menu items shown and run only while the world is in front,
// under the package; append-only toward other packages; reserved titles and app shortcuts refused
// (25 3.6, 7.1 menu rows).
func TestJSMenu(t *testing.T) {
	g, menus := newMenuRig(t, nil)
	realm := g.mustLoad("achaea", "map", `export function start() {
  const a = wpmu.ui.menu.add({path: "Map/Show map", shortcut: "Ctrl+Shift+M", onClick: () => wpmu.events.raise("clicked", "show")});
  const sep = wpmu.ui.menu.add({path: "Map", separator: true});
  const steal = wpmu.ui.menu.add({path: "Palette", shortcut: "Ctrl+K", onClick: () => {}});
  let spoof = "";
  try { wpmu.ui.menu.add({path: "Update", top: "Security...", onClick: () => {}}); } catch (e) { spoof = String(e); }
  const top = wpmu.ui.menu.add({path: "Find", top: "Achaea tools", onClick: () => {}});
  wpmu.events.raise("added", a.id, steal.notice, spoof, wpmu.ui.menu.list().length);
}`)
	r, ok := g.bus.find("added")
	if !ok {
		t.Fatalf("not added; logs %v", g.logs)
	}
	id := int(r.args[0].(float64))
	if !strings.Contains(r.args[1].(string), "Command palette") || !strings.Contains(r.args[2].(string), "app's own menus") || r.args[3].(float64) != 4 {
		t.Errorf("results %v", r.args)
	}
	menus.SetFocus("achaea")
	mm := menus.Model()
	if mm.Tools == nil || mm.Tools.Children[0].Title != "map" || mm.Tools.Children[0].Hover != "package map in world achaea" || len(mm.Top) != 1 {
		t.Fatalf("model %+v", mm)
	}
	if c, ok := menus.Shortcut("Ctrl+Shift+M"); !ok || c.ID != id {
		t.Fatalf("shortcut %v %v", c, ok)
	}
	if err := menus.Run("achaea", id); err != nil {
		t.Fatal(err)
	}
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("clicked"); !ok || r.args[0] != "show" {
		t.Fatalf("onClick did not run; logs %v", g.logs)
	}
	menus.SetFocus("nexus")
	if menus.Model().Tools != nil || menus.Run("achaea", id) == nil {
		t.Error("achaea's items with nexus in front")
	}

	// another package of the world cannot touch them
	g.mustLoad("achaea", "thief", `export function start() {
  let upd = "";
  try { wpmu.ui.menu.update(`+itoa(id)+`, {name: "Hijacked"}); } catch (e) { upd = String(e); }
  wpmu.events.raise("thief", upd, wpmu.ui.menu.remove(`+itoa(id)+`), wpmu.ui.menu.list().length);
}`)
	if r, ok := g.bus.find("thief"); !ok || !strings.Contains(r.args[0].(string), "of yours") || r.args[1] != false || r.args[2].(float64) != 0 {
		t.Errorf("thief: %v %v", r, ok)
	}
	set := menus.World("achaea")
	if c, _ := set.Get(id); c.Name != "Show map" {
		t.Errorf("renamed: %+v", c)
	}
	// the package's items go with it
	realm.Close()
	if len(set.Owned("pkg:map")) != 0 {
		t.Errorf("items left after the package stopped: %v", set.Owned("pkg:map"))
	}
}

// TestJSMenuPermission: the host's decision: Ask hides items until the answer, a refusal removes
// them and logs; an extension's items are app menus behind ui:client.
func TestJSMenuPermission(t *testing.T) {
	var answers []func(bool)
	decision := perm.Ask
	var menus *wm.Menus
	g, m := newMenuRig(t, func(o *Options) {
		o.MenuTarget = func(world string, p perm.Principal) (wm.MenuTarget, bool) {
			decide := func(a func(bool)) perm.Decision { answers = append(answers, a); return decision }
			if p.Kind == perm.Extension {
				return wm.MenuTarget{Set: menus.App(), Owner: ui.Owner("ext:" + p.ID), Package: p.ID, Decide: decide}, true
			}
			return wm.MenuTarget{Set: menus.World(world), Owner: ui.Owner("pkg:" + p.ID), Package: p.ID, Decide: decide}, true
		}
	})
	menus = m
	g.mustLoad("achaea", "p", `export function start() {
  wpmu.ui.menu.add({path: "Yes", onClick: () => {}});
  wpmu.ui.menu.add({path: "No", onClick: () => {}});
}`)
	set := menus.World("achaea")
	if len(set.List()) != 0 || len(answers) != 2 {
		t.Fatalf("pending items shown: %v (%d asks)", set.List(), len(answers))
	}
	answers[0](true)
	answers[1](false)
	if l := set.List(); len(l) != 1 || l[0].Name != "Yes" {
		t.Errorf("after answers: %v", l)
	}
	if !strings.Contains(strings.Join(g.logs, "\n"), `the menu item "No" was not added`) {
		t.Errorf("logs %v", g.logs)
	}
	decision = perm.Deny
	g.mustLoad("achaea", "q", `export function start() {
  let err = ""; try { wpmu.ui.menu.add({path: "X", onClick: () => {}}); } catch (e) { err = String(e); }
  wpmu.events.raise("denied", err);
}`)
	if r, ok := g.bus.find("denied"); !ok || !strings.Contains(r.args[0].(string), "not allowed") {
		t.Errorf("deny: %v", r)
	}
	// an extension (client-level): app menus
	decision = perm.Allow
	var ext *Realm
	g.rs.World("achaea").Load(perm.Principal{Kind: perm.Extension, ID: "speech"}, Package{Files: map[string]string{"main.js": `export function start() {
  wpmu.ui.menu.add({path: "Speech/Voices", onClick: () => {}});
}`}, Entry: "main.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		ext = r
	})
	g.loop.RunUntilIdle()
	if ext == nil {
		t.Fatal("extension did not load")
	}
	if l := menus.App().List(); len(l) != 1 || l[0].World != "" || l[0].MenuPath != "Speech" {
		t.Errorf("app menus: %v; logs %v", l, g.logs)
	}
}

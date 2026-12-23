// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

type menuFakeHost struct {
	*fakeHost
	menus    *wm.Menus
	decision perm.Decision
	answers  []func(bool)
}

// MenuTarget: "ext" is a client-level package (app menus), anything else a package of Achaea.
func (h *menuFakeHost) MenuTarget(_, owner string) (wm.MenuTarget, bool) {
	decide := func(answer func(bool)) perm.Decision {
		if h.decision == perm.Ask {
			h.answers = append(h.answers, answer)
		}
		return h.decision
	}
	if owner == "ext" {
		return wm.MenuTarget{Set: h.menus.App(), Owner: "ext:ext", Package: "ext", Decide: decide}, true
	}
	return wm.MenuTarget{Set: h.menus.World("Achaea"), Owner: ui.Owner("pkg:" + owner), Package: owner, Decide: decide}, true
}

func newMenuRT(t *testing.T) (*Runtime, *menuFakeHost) {
	t.Helper()
	base := newFakeHost()
	h := &menuFakeHost{fakeHost: base, menus: wm.NewMenus(nil)}
	h.menus.Attach("Achaea", wm.NewCommandSet(nil, nil))
	h.menus.Attach("Nexus", wm.NewCommandSet(nil, nil))
	rt := New(h, Options{Clock: base})
	base.rt = rt
	t.Cleanup(rt.Close)
	return rt, h
}

// TestLuaMenu: wpmu.ui.menu adds world menu items that run their function while the world is in
// front, under the package's submenu; 25 7.1 menu rows for the native Lua binding.
func TestLuaMenu(t *testing.T) {
	rt, h := newMenuRT(t)
	if err := rt.LoadString("mapper", `
		id = wpmu.ui.menu.add{path = "Map/Show map", fn = function() wpmu.send("map") end, shortcut = "Ctrl+Shift+M"}.id
		sep = wpmu.ui.menu.add{path = "Map", separator = true}
		top = wpmu.ui.menu.add{path = "Find room", top = "Achaea tools", fn = function() wpmu.send("find") end}
		bad, badmsg = wpmu.ui.menu.add{path = "Spoof", top = "Security...", fn = function() end}
		steal = wpmu.ui.menu.add{path = "Palette", shortcut = "Ctrl+K", fn = function() end}
		stealmsg = steal.notice
		steal = steal.id
		mine = #wpmu.ui.menu.list()
		for _, k in ipairs{"bad", "badmsg", "steal", "stealmsg", "mine", "id"} do wpmu.var.set(k, tostring(_ENV and _ENV[k] or _G[k])) end
	`); err != nil {
		t.Fatal(err)
	}
	got := func(k string) string {
		return strings.Trim(rt.Inspect("", `wpmu.var.get("`+k+`")`).Values[0].Text, `"`)
	}
	if got("bad") != "nil" || !strings.Contains(got("badmsg"), "app's own menus") {
		t.Errorf("reserved title: %s %s", got("bad"), got("badmsg"))
	}
	if got("steal") == "nil" || !strings.Contains(got("stealmsg"), "Command palette") {
		t.Errorf("app shortcut: %s %s", got("steal"), got("stealmsg"))
	}
	if got("mine") != "4" {
		t.Errorf("list: %s", got("mine"))
	}
	h.menus.SetFocus("Achaea")
	mm := h.menus.Model()
	if mm.Tools == nil || mm.Tools.Children[0].Title != "mapper" || len(mm.Top) != 1 || mm.Top[0].Title != "Achaea tools" {
		t.Fatalf("model: %+v", mm)
	}
	c, ok := h.menus.Shortcut("Ctrl+Shift+M")
	if !ok || c.World != "Achaea" || c.OwnerText() != "package mapper in world Achaea" {
		t.Fatalf("shortcut: %+v %v", c, ok)
	}
	if err := h.menus.Run("Achaea", c.ID); err != nil {
		t.Fatal(err)
	}
	h.advance(0)
	if len(h.sends) != 1 || h.sends[0].text != "map" {
		t.Errorf("the item's function: %v\n%s", h.sends, h.logText())
	}
	h.menus.SetFocus("Nexus")
	if err := h.menus.Run("Achaea", c.ID); err == nil {
		t.Error("ran with another world in front")
	}
	if h.menus.Model().Tools != nil {
		t.Error("Achaea's menu shown with Nexus in front")
	}

	// another package cannot change or remove them, and does not see them
	if err := rt.LoadString("other", `
		local id = tonumber(wpmu.var.get("id"))
		local u = wpmu.ui.menu.update(id, {name = "Hijacked"})
		wpmu.var.set("u", tostring(u))
		wpmu.var.set("r", tostring(wpmu.ui.menu.remove(id)))
		wpmu.var.set("theirs", tostring(#wpmu.ui.menu.list()))
	`); err != nil {
		t.Fatal(err)
	}
	if got("u") != "nil" || got("r") != "false" || got("theirs") != "0" {
		t.Errorf("another package: update %s remove %s list %s", got("u"), got("r"), got("theirs"))
	}
	if c, _ := h.menus.World("Achaea").Get(c.ID); c.Name != "Show map" {
		t.Errorf("renamed by another package: %+v", c)
	}
	if err := rt.LoadString("mapper", `wpmu.var.set("own", tostring(wpmu.ui.menu.update(1, {checked = true}).ok))`); err != nil {
		t.Fatal(err)
	}
	if got("own") != "true" {
		t.Errorf("the owner's update: %s", got("own"))
	}

	// unloading the package removes its items
	rt.Unload("mapper")
	if l := h.menus.World("Achaea").List(); len(l) != 0 {
		t.Errorf("after unload: %+v", l)
	}
}

// TestLuaMenuPermission: deny refuses; ask hides the item until the answer; a refusal removes it
// and logs; a client-level package's items are app menus.
func TestLuaMenuPermission(t *testing.T) {
	rt, h := newMenuRT(t)
	h.decision = perm.Deny
	if err := rt.LoadString("p", `wpmu.var.set("d", tostring((wpmu.ui.menu.add{path = "X", fn = function() end})))`); err != nil {
		t.Fatal(err)
	}
	if v := rt.Inspect("", `wpmu.var.get("d")`).Values[0].Text; v != `"nil"` {
		t.Errorf("deny: %s", v)
	}
	h.decision = perm.Ask
	if err := rt.LoadString("q", `a = wpmu.ui.menu.add{path = "Y", fn = function() end}
		b = wpmu.ui.menu.add{path = "Z", fn = function() end}`); err != nil {
		t.Fatal(err)
	}
	set := h.menus.World("Achaea")
	if len(set.List()) != 0 || len(set.Owned("pkg:q")) != 2 {
		t.Fatalf("pending items shown or missing: %v / %v", set.List(), set.Owned("pkg:q"))
	}
	h.answers[0](true)
	h.answers[1](false)
	if l := set.List(); len(l) != 1 || l[0].Name != "Y" {
		t.Errorf("after the answers: %v", l)
	}
	if !strings.Contains(h.logText(), `the menu item "Z" was not added`) {
		t.Errorf("no log line: %s", h.logText())
	}
	h.decision = perm.Allow
	if err := rt.LoadString("ext", `e = wpmu.ui.menu.add{path = "Speech/Voices", fn = function() end}`); err != nil {
		t.Fatal(err)
	}
	if l := h.menus.App().List(); len(l) != 1 || l[0].World != "" || l[0].MenuPath != "Speech" {
		t.Errorf("app menus: %v", l)
	}
}

// TestLuaMenuNoHost: without a MenuHost wpmu.ui.menu says menus are not available.
func TestLuaMenuNoHost(t *testing.T) {
	r, _ := newRT(t, Options{})
	res := r.Inspect("w", `select(2, wpmu.ui.menu.add{path = "X", fn = function() end})`)
	if res.Error != nil || !strings.Contains(res.Values[0].Text, "not available") {
		t.Errorf("%+v", res)
	}
}

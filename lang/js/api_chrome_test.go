// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

// A section carries order, group and icon; sections sort by order; bad values are refused.
func TestLauncherSectionOrderGroupIcon(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/one", `
export function start() {
  wpmu.ui.menu.section.set({id: "b", title: "B", order: 20, group: "Layouts", icon: "layout", items: [{id: "x", label: "X", icon: "star", run() {}}]});
  wpmu.ui.menu.section.set({id: "a", title: "A", order: 10, items: [{id: "y", label: "Y", run() {}}]});
}`, perm.UIClient)
	s := c.rs.MenuSections()
	if len(s) != 2 || s[0].ID != "a" || s[1].Group != "Layouts" || s[1].Icon != "layout" || s[1].Items[0].Icon != "star" || s[0].Order != 10 {
		t.Fatalf("sections %+v", s)
	}
	for _, bad := range []string{`{id: "z", title: "T", icon: "Bad Icon"}`, `{id: "z", title: "T", order: 5000}`} {
		if got := c.run(r, `wpmu.ui.menu.section.set(`+bad+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s accepted: %s", bad, got)
		}
	}
}

// ui.commands.set: stored, run with the world in front, hidden ids kept, removed with the package;
// needs ui:client; chrome.info answers with no permission.
func TestChromeCommands(t *testing.T) {
	changed := 0
	c := newClientRig(t)
	c.rs.o.OnChromeCommands = func() { changed++ }
	c.rs.o.ChromeInfo = func() ChromeInfo {
		return ChromeInfo{Platform: "windows", TitleBar: "integrated", MenuStyle: "menubar", WidthClass: "wide", Launcher: true}
	}
	r := c.extension(true, "c/waypointmu/cmds", `
export function start() {
  wpmu.ui.commands.set({id: "tools", hide: ["help"], items: [{id: "go", label: "Go", icon: "star", order: 3, where: ["toolbar"], run: (w) => wpmu.events.raise("ran", w)}]});
}`, perm.UIClient)
	sets := c.rs.ChromeCommands()
	if len(sets) != 1 || sets[0].Hide[0] != "help" || sets[0].Items[0].Order != 3 || sets[0].Items[0].Where[0] != "toolbar" || changed != 1 {
		t.Fatalf("sets %+v %d", sets, changed)
	}
	c.bus.got = nil
	if err := c.rs.RunChromeCommand("c/waypointmu/cmds", "tools", "go", "Disc"); err != nil {
		t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	if g, ok := c.bus.find("ran"); !ok || g.args[0] != "Disc" {
		t.Fatalf("run %v %v", ok, g)
	}
	if got := c.run(r, `wpmu.ui.chrome.info().platform`); got != `"windows"` {
		t.Fatalf("info %s", got)
	}
	if got := c.run(r, `wpmu.ui.chrome.info().device`); got != `"desktop"` {
		t.Fatalf("device %s", got)
	}
	heard := c.run(r, `(globalThis.seen = "", wpmu.events.on("chrome.changed", i => { globalThis.seen = i.platform + " " + i.device; }), "on")`)
	c.rs.ChromeChanged(ChromeInfo{Platform: "ios", Device: "tablet"}, nil)
	c.loop.RunUntilIdle()
	if got := c.run(r, `globalThis.seen`); got != `"ios tablet"` {
		t.Fatalf("chrome.changed %s %s", heard, got)
	}
	no := c.extension(true, "c/waypointmu/plain", `export function start() {}`)
	if got := c.run(no, `wpmu.ui.commands.set({id: "a", items: []})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:client: %s", got)
	}
	if got := c.run(no, `wpmu.ui.chrome.info().menuStyle`); got != `"menubar"` {
		t.Fatalf("info needs no permission: %s", got)
	}
	r.Close()
	if len(c.rs.ChromeCommands()) != 0 {
		t.Fatal("commands outlived their package")
	}
}

// The allow/deny matrix of the chrome tiers: own items need ui:client; hiding built-ins and ordering among
// them need ui:chrome.arrange; replacing a built-in is for first-party (Official) packages only.
func TestChromeTiers(t *testing.T) {
	c := newClientRig(t)
	body := `export function start() {}`
	third := c.extension(false, "thirdparty/ext", body, perm.UIClient)
	arranger := c.extension(false, "thirdparty/arranger", body, perm.UIClient, perm.UIChromeArrange)
	first := c.extension(true, "c/waypointmu/first", body, perm.UIClient)
	hide := `wpmu.ui.commands.set({id: "h", hide: ["help"], items: []})`
	replace := `wpmu.ui.commands.set({id: "r", items: [{id: "s", label: "Settings", replaces: "settings", run() {}}]})`
	own := `wpmu.ui.commands.set({id: "o", items: [{id: "m", label: "Mine", run() {}}]})`
	for _, tc := range []struct {
		name string
		r    *Realm
		js   string
		ok   bool
	}{
		{"third party adds its own", third, own, true},
		{"third party cannot hide built-ins", third, hide, false},
		{"third party cannot replace built-ins", third, replace, false},
		{"arranger can hide", arranger, hide, true},
		{"arranger cannot replace", arranger, replace, false},
		{"first party can hide", first, hide, true},
		{"first party can replace", first, replace, true},
	} {
		got := c.run(tc.r, tc.js)
		if tc.ok == strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", tc.name, got)
		}
	}
	// a block's place among the built-in blocks: clamped to 100 without the permission, kept with it
	set := func(r *Realm, id string) {
		c.run(r, `wpmu.ui.menu.section.set({id: "`+id+`", title: "T", order: 5, heading: "Hd", items: [{id: "a", label: "A", run() {}}]})`)
	}
	set(third, "t")
	set(arranger, "a")
	set(first, "f")
	got := map[string]int{}
	var heading string
	for _, s := range c.rs.MenuSections() {
		got[s.Package] = s.Order
		heading = s.Heading
	}
	if got["thirdparty/ext"] != 100 || got["thirdparty/arranger"] != 5 || got["c/waypointmu/first"] != 5 || heading != "Hd" {
		t.Fatalf("orders %v heading %q", got, heading)
	}
}

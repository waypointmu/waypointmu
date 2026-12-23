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
	r := c.extension(true, "waypointmu/one", `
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
	r := c.extension(true, "waypointmu/cmds", `
export function start() {
  wpmu.ui.commands.set({id: "tools", hide: ["help"], items: [{id: "go", label: "Go", icon: "star", order: 3, where: ["toolbar"], run: (w) => wpmu.events.raise("ran", w)}]});
}`, perm.UIClient)
	sets := c.rs.ChromeCommands()
	if len(sets) != 1 || sets[0].Hide[0] != "help" || sets[0].Items[0].Order != 3 || sets[0].Items[0].Where[0] != "toolbar" || changed != 1 {
		t.Fatalf("sets %+v %d", sets, changed)
	}
	c.bus.got = nil
	if err := c.rs.RunChromeCommand("waypointmu/cmds", "tools", "go", "Disc"); err != nil {
		t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	if g, ok := c.bus.find("ran"); !ok || g.args[0] != "Disc" {
		t.Fatalf("run %v %v", ok, g)
	}
	if got := c.run(r, `wpmu.ui.chrome.info().platform`); got != `"windows"` {
		t.Fatalf("info %s", got)
	}
	no := c.extension(true, "waypointmu/plain", `export function start() {}`)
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

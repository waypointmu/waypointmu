// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.layouts in Lua: the same save, load, list, remove, export and import as JavaScript.
func TestLuaLayoutsAndGPlus(t *testing.T) {
	g := newStdRig(t)
	dir := t.TempDir()
	m, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 120, H: 40})
	g.r.SetLayouts(LayoutsHost{Path: func(w string) string { return filepath.Join(dir, w+".json") },
		WM: func(string) *wm.WM { return m }, Front: "gui"})
	g.r.SetGPlus(func(string) any { return map[string]any{"active": true, "layout": "bridge", "views": []any{}} })
	m.Profile("gui").DockTo("pkg:x/map", "left", wm.Depth{})
	load := func(allowed bool, body string) error {
		var perms []string
		if allowed {
			perms = []string{"waypointmu-engine/ui:layout"}
		}
		return g.load("demo/lay", perms, "function start(api)\n"+body+"\nend")
	}
	if err := load(true, `
assert(wpmu.ui.layouts.save("night"))
assert(wpmu.ui.layouts.list()[1] == "night")
local doc = assert(wpmu.ui.layouts.export("night"))
assert(wpmu.ui.layouts.load("night"))
assert(wpmu.ui.layouts.remove("night"))
assert(#wpmu.ui.layouts.list() == 0)
assert(wpmu.ui.layouts.import(doc)[1] == "night")
assert(wpmu.ui.layouts.save("default") == nil)
assert(wpmu.ui.layouts.import("garbage") == nil)
assert(wpmu.world.gplus().layout == "bridge")
`); err != nil {
		t.Fatal(err)
	}
	err = load(false, `assert(wpmu.ui.layouts.list())
`)
	if err == nil || !strings.Contains(err.Error(), "ui:layout") {
		t.Fatalf("without the permission: %v", err)
	}
}

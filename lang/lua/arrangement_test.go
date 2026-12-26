// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.arrangement in Lua: the same get and set as JavaScript.
func TestLuaArrangement(t *testing.T) {
	g := newStdRig(t)
	dir := t.TempDir()
	m, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 120, H: 40})
	var offered []string
	g.r.SetArrangement(ArrangementHost{Default: func(world, owner string, a []byte) (bool, error) {
		offered = append(offered, owner+" "+string(a))
		return true, nil
	}, Path: func(w string) string { return filepath.Join(dir, w+".json") },
		WM: func(string) *wm.WM { return m }, Front: "gui"})
	g.r.SetGPlus(func(string) any { return map[string]any{"active": true, "layout": "bridge", "views": []any{}} })
	g.r.SetControl(func(string) any { return map[string]any{"controller": "Relay1", "mine": false} })
	m.Profile("gui").DockTo("pkg:x/map", "left", wm.Depth{})
	load := func(allowed bool, body string) error {
		var perms []string
		if allowed {
			perms = []string{"waypointmu-engine/ui:arrangement"}
		}
		return g.load("demo/lay", perms, "function start(api)\n"+body+"\nend")
	}
	if err := load(true, `
assert(wpmu.ui.layouts == nil)
local a = assert(wpmu.ui.arrangement.get())
assert(a.edges.left)
assert(wpmu.ui.arrangement.set({}))
assert(wpmu.ui.arrangement.get().edges == nil)
assert(wpmu.ui.arrangement.set(a))
assert(wpmu.ui.arrangement.get().edges.left)
assert(wpmu.ui.arrangement.set({edges = {middle = {}}}) == nil)
assert(wpmu.world.gplus().layout == "bridge")
assert(wpmu.ui.arrangement.set({widgets = {root = {kind = "region", id = "below", tabs = {}}}}, {default = true}) == true)
assert(wpmu.world.control().controller == "Relay1")
assert(wpmu.world.control().mine == false)
`); err != nil {
		t.Fatal(err)
	}
	if len(offered) != 1 || !strings.HasPrefix(offered[0], "pkg:demo/lay ") || !strings.Contains(offered[0], `"below"`) {
		t.Fatalf("a default: %q", offered)
	}
	err = load(false, "assert(wpmu.ui.arrangement.get())")
	if err == nil || !strings.Contains(err.Error(), "ui:arrangement") {
		t.Fatalf("without the permission: %v", err)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// A package compiles a template once, mounts it as a window, and GMCP updates arrive as values
// with no script run (docs/design/41-component-system.md).
func TestCompiledTemplateWindow(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("a", "v", `export function start() {
		const tree = wpmu.ui.compile('<vbox><bar id="hp" label="HP" value="{gmcp.Char.Vitals.hp}" max="{data.max}"/>' +
			'<each id="list" in="{gmcp.Char.Items}"><button text="{item.name}" on-click="drink {item.name}"/></each></vbox>');
		wpmu.ui._raw.wm.data.set("max", 200);
		wpmu.ui._raw.wm.window({ id: "v", surface: "dock", dock: "right" }, tree);
		wpmu.events.raise("caps", wpmu.supports("ui.each"), wpmu.supports("layout.flex"));
	}`)
	u.gmcp("a", map[string]ui.Value{"Char": map[string]ui.Value{"Vitals": map[string]ui.Value{"hp": "120"},
		"Items": []ui.Value{map[string]ui.Value{"id": "1", "name": "ale"}}}})
	hp, tree := u.findNode("a", "hp")
	if hp == nil || hp.Props["value"] != 120.0 || hp.Props["max"] != 200.0 {
		t.Fatalf("gauge %+v", hp)
	}
	item, _ := u.findNode("a", "list.1.0")
	if item == nil || item.Props["text"] != "ale" {
		t.Fatalf("item %+v", item)
	}
	if err := u.trees.Emit(tree, "list.1.0", "click", nil); err != nil {
		t.Fatal(err)
	}
	u.loop.RunUntilIdle()
	if len(u.cmds) != 1 || u.cmds[0] != "drink ale" {
		t.Fatalf("commands %q", u.cmds)
	}
}

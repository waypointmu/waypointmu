// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// The Lua spelling of lang/js TestCompiledTemplateWindow: tables are the source format.
func TestCompiledTemplateWindow(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	g := newStdRig(t)
	if err := g.load("demo/vitals", nil, `
function start(api)
  local tree = wpmu.ui.compile({
    components = { Vital = { props = { name = "", value = 0 }, view = { widget = "bar", props = { label = "{name}", value = "{value}", max = "100" } } } },
    view = { widget = "col", children = {
      { widget = "Vital", id = "hp", props = { name = "HP", value = "{gmcp.Char.Vitals.hp}" } },
      { widget = "each", id = "list", props = { ["in"] = "{gmcp.Char.Items}" }, children = { { widget = "label", props = { text = "{item}" } } } },
    } },
  })
  wpmu.ui._raw.wm.window({ id = "v" }, tree)
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	if err := g.trees.SetData("engine", "w", "gmcp", map[string]ui.Value{"Char": map[string]ui.Value{
		"Vitals": map[string]ui.Value{"hp": 42.0}, "Items": []ui.Value{"ale", "bread"}}}); err != nil {
		t.Fatal(err)
	}
	found := map[ui.NodeID]ui.Value{}
	for _, tr := range g.trees.Snapshot("w").Trees {
		var walk func(n *ui.Node)
		walk = func(n *ui.Node) {
			if v := n.Props["value"]; v != nil {
				found[n.ID] = v
			}
			if v := n.Props["text"]; v != nil {
				found[n.ID] = v
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(tr.Root)
	}
	if found["hp"] != 42.0 || found["list.0.0"] != "ale" || found["list.1.0"] != "bread" {
		t.Fatalf("drawn %v", found)
	}
}

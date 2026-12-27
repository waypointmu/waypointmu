// SPDX-License-Identifier: GPL-3.0-or-later

package headless

// A package's script shows a 3D view with the "mud3d" node: models by path, placed by the engine.

import (
	"testing"
	"time"
)

func TestScriptShows3DView(t *testing.T) {
	dir := packDir(t, map[string]string{
		"mudpackage.json": manifest("dev/trek/view", "world", "lua", ""),
		"main.lua": `function start(api)
  local r = wpmu.ui._raw.wm.window({ id = "viewscreen", role = "viewscreen" }, { id = "v", widget = "mud3d", props = { objects = {} } })
  wpmu.ui._raw.wm.patch(r.tree, { { op = "set_prop", node = "v", prop = "objects",
    value = { { key = "a", model = "ship.mud3de", bearing = 0, distance = 600 }, { key = "b", model = "../x.mud3de", bearing = 5, distance = 600 } } } })
end`,
		"ship.mud3de": `{"mud3de":1,"name":"ship","title":"Ship","faction":"accord","size_m":300,"view":[35,28],
"parts":[["loft","body","hull","hull",{"sections":[[-10,1,1,0,0],[0,4,2,0,0],[10,1,1,0,0]]}]]}`,
		"gmcp.xml": `<gmcp><routes><route kind="room" view="v"/></routes><views><view name="v"><layout file="v.xml" requires=""/></view></views></gmcp>`,
		"v.xml":    `<layout id="v" version="1"><screen id="v"><viewscreen id="vs" fallback="label" label="Ahead"/><textport/></screen></layout>`,
	})
	h, err := New(Options{Emit: discard{}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := h.Load(Spec{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		snapshot, _ := h.gh.Model()
		for _, tree := range snapshot.Trees {
			scene, _ := tree.Root.Props["scene"].(map[string]any)
			parts, _ := scene["parts"].([]any)
			if tree.Root.ID != "v" || len(parts) != 2 {
				continue
			}
			kinds := map[string]any{}
			for _, p := range parts {
				kinds[p.(map[string]any)["key"].(string)] = p.(map[string]any)["kind"]
			}
			if kinds["a"] != "model" || kinds["b"] != "none" || tree.Root.Props["picture"] == nil {
				t.Fatalf("%v %v", kinds, tree.Root.Props["picture"])
			}
			return
		}
		if time.Now().After(end) {
			t.Fatal("no 3D view")
		}
	}
}

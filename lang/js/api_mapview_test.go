// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// The mapview calls from JavaScript leave the scene ui/wm/testdata/mapview-parity.json has; the Lua
// test of the same name makes the same calls and is held to the same file.
func TestMapviewParity(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	u := newUIRig(t)
	u.mustLoad("fs", "map", `export function start() {
  const raw = wpmu.ui._raw, map = raw.mapview;
  const art = JSON.stringify({ format: 1, viewBox: [0, 0, 40, 40],
    layers: [{ id: "forest", box: [0, 0, 40, 40], svg: '<rect fill="{{fill}}"/>', slots: { fill: "#2d5a3d" } }] });
  const win = raw.wm.window({ id: "map" }, { id: "m", widget: "mapview", props: { symbols: art, alt: "Map" } });
  map.load(win.tree, "m", { cell: 32, rooms: [
      { id: "1", x: 0, y: 0, z: 0, terrain: "forest", states: ["locked"] },
      { id: "2", x: 1, y: 0, z: 0, symbol: "forest" },
      { id: "3", x: 2, y: 0, z: 1 }],
    links: [{ id: "1:e", from: "1", to: "2" }] });
  map.patch(win.tree, "m", { rooms: { set: [{ id: "4", x: 3, y: 0, z: 0 }, { id: "2", x: 1, y: 1, z: 0 }], remove: ["3"] },
    links: { remove: ["1:e"] } });
  map.markers(win.tree, "m", [{ id: "you", room: "1", name: "You" }]);
  map.view(win.tree, "m", { x: 1, y: 0, z: 0, zoom: 1.5, follow: "you" });
  map.highlight(win.tree, "m", ["1", "2"], { color: "accent" });
  map.mode(win.tree, "m", "tiles");
  map.effects(win.tree, "m", { sight: 3, weather: "rain" });
  map.pack(win.tree, "m", "");
  let refused = map.packs().length;
  for (const bad of [() => map.patch(win.tree, "m", { exits: {} }),
                     () => map.patch(win.tree, "m", { rooms: { set: [{ x: 1 }] } }),
                     () => map.load(win.tree, "m", { rooms: [{ id: "a" }, { id: "a" }] }),
                     () => map.mode(win.tree, "m", "isometric"),
                     () => map.pack(win.tree, "m", "user:../up")]) {
    try { bad(); } catch (e) { refused++; }
  }
  wpmu.events.raise("map", refused);
}`)
	r, ok := u.bus.find("map")
	if !ok || r.args[0] != float64(5) {
		t.Fatalf("refused: %+v", r)
	}
	var n *ui.Node
	for w := range u.wms {
		if found, _ := u.findNode(w, "m"); found != nil {
			n = found
		}
	}
	if n == nil {
		t.Fatal("no mapview node")
	}
	checkMapviewParity(t, n)
}

func checkMapviewParity(t *testing.T, n *ui.Node) {
	t.Helper()
	view := n.Props["view"].(map[string]ui.Value)
	delete(view, "seq")
	delete(n.Props, "symbols") // inline art, spelled by each language's JSON writer
	b, _ := json.MarshalIndent(n.Props, "", "  ")
	const file = "../../ui/wm/testdata/mapview-parity.json"
	if os.Getenv("MAPVIEW_GOLDEN") != "" {
		if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got, exp any
	_ = json.Unmarshal(b, &got)
	if err := json.Unmarshal(want, &exp); err != nil || !reflect.DeepEqual(got, exp) {
		t.Fatalf("the scene differs from %s:\n%s", file, b)
	}
}

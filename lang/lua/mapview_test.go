// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// The calls of lang/js TestMapviewParity, from Lua, held to the same scene.
func TestMapviewParity(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	g := newStdRig(t)
	if err := g.load("demo/map", nil, `
function start(api)
  local raw = wpmu.ui._raw
  local map = raw.mapview
  local art = '{"format":1,"viewBox":[0,0,40,40],"layers":[{"id":"forest","box":[0,0,40,40],"svg":"<rect fill=\\"{{fill}}\\"/>","slots":{"fill":"#2d5a3d"}}]}'
  local win = raw.wm.window({id = "map"}, {id = "m", widget = "mapview", props = {symbols = art, alt = "Map"}})
  map.load(win.tree, "m", {cell = 32, rooms = {
      {id = "1", x = 0, y = 0, z = 0, terrain = "forest", states = {"locked"}},
      {id = "2", x = 1, y = 0, z = 0, symbol = "forest"},
      {id = "3", x = 2, y = 0, z = 1}},
    links = {{id = "1:e", from = "1", to = "2"}}})
  map.patch(win.tree, "m", {rooms = {set = {{id = "4", x = 3, y = 0, z = 0}, {id = "2", x = 1, y = 1, z = 0}}, remove = {"3"}},
    links = {remove = {"1:e"}}})
  map.markers(win.tree, "m", {{id = "you", room = "1", name = "You"}})
  map.view(win.tree, "m", {x = 1, y = 0, z = 0, zoom = 1.5, follow = "you"})
  map.highlight(win.tree, "m", {"1", "2"}, {color = "accent"})
  map.mode(win.tree, "m", "tiles")
  map.effects(win.tree, "m", {sight = 3, weather = "rain"})
  map.pack(win.tree, "m", "")
  local refused = #map.packs()
  for _, bad in ipairs({
    function() map.patch(win.tree, "m", {exits = {}}) end,
    function() map.patch(win.tree, "m", {rooms = {set = {{x = 1}}}}) end,
    function() map.load(win.tree, "m", {rooms = {{id = "a"}, {id = "a"}}}) end,
    function() map.mode(win.tree, "m", "isometric") end,
    function() map.pack(win.tree, "m", "user:../up") end,
  }) do
    if not pcall(bad) then refused = refused + 1 end
  end
  api:log("info", "refused " .. refused)
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	if !strings.Contains(g.logs(), "refused 5") {
		t.Fatal(g.logs())
	}
	var n *ui.Node
	for _, w := range g.m.Windows("") {
		if w.Spec.ID == "map" {
			ts, _ := g.trees.Snapshot("w").Tree(w.Tree)
			var walk func(x *ui.Node)
			walk = func(x *ui.Node) {
				if x.ID == "m" {
					n = x
				}
				for _, c := range x.Children {
					walk(c)
				}
			}
			walk(ts.Root)
		}
	}
	if n == nil {
		t.Fatal("no mapview node")
	}
	view := n.Props["view"].(map[string]ui.Value)
	delete(view, "seq")
	delete(n.Props, "symbols")
	b, _ := json.Marshal(n.Props)
	want, err := os.ReadFile("../../ui/wm/testdata/mapview-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	var got, exp any
	_ = json.Unmarshal(b, &got)
	if err := json.Unmarshal(want, &exp); err != nil || !reflect.DeepEqual(got, exp) {
		t.Fatalf("the scene differs from JavaScript's:\n%s", b)
	}
}

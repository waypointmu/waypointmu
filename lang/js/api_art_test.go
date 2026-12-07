// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "testing"

// Compiled art through the same host functions as Lua: info, states and a played animation.
func TestArtHostAPI(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("fs", "art", `export function start() {
  const art = JSON.stringify({ format: 1, viewBox: [0, 0, 10, 10],
    layers: [{ id: "a", box: [0, 0, 10, 10], svg: '<rect fill="{{fill}}"/>', slots: { fill: "#000" } }],
    states: { on: { a: { fill: "#f00" } } },
    animations: [{ id: "fade", target: "a", slot: "opacity", keys: [[0, 0], [100, 1]] }] });
  const i = wpmu.ui._raw.mudart.info(art);
  const f = wpmu.ui._raw.mudart.frame(art, { states: ["on"], animations: [{ id: "fade", play: 3 }] });
  wpmu.events.raise("art", i.states[0] + " " + f.layers[0].anim.tracks[0].run + " " + f.layers[0].svg.includes("#f00"));
}`)
	if r, ok := u.bus.find("art"); !ok || r.args[0] != "on 3 true" {
		t.Fatalf("%+v", r)
	}
}

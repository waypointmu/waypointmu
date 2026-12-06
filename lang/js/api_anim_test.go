// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

// TestAnimHostAPIDrivesElements: cairn-js's abi.anim calls, as wpmu.ui._raw.anim, start a tween on
// a window-model element; the loop clock steps it; done fires on a later turn; a bad easing and a
// bad property are refused.
func TestAnimHostAPIDrivesElements(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("fs", "anim", `export function start() {
  wpmu.ui.el.create("label", "hp", { text: "HP" });
  const id = wpmu.ui._raw.anim.tween("hp", { opacity: 0 }, { ms: 200, ease: "linear" });
  wpmu.ui._raw.anim.done(id, () => wpmu.events.raise("anim-done"));
  try { wpmu.ui._raw.anim.tween("hp", { opacity: 0 }, { ms: 10, ease: "wobble" }); wpmu.events.raise("refusal", "accepted"); }
  catch (e) { wpmu.events.raise("refusal", "refused"); }
  try { wpmu.ui._raw.anim.tween("hp", { text: 0 }, { ms: 10 }); wpmu.events.raise("property", "accepted"); }
  catch (e) { wpmu.events.raise("property", "refused"); }
}`)
	if r, ok := u.bus.find("refusal"); !ok || r.args[0] != "refused" {
		t.Fatalf("an unknown easing was not refused: %+v", r)
	}
	if r, ok := u.bus.find("property"); !ok || r.args[0] != "refused" {
		t.Fatalf("a property that is not animatable was not refused: %+v", r)
	}
	u.clk.Advance(100 * time.Millisecond)
	u.loop.RunUntilIdle()
	if op := drawnOpacity(u, "fs"); op < 0.3 || op > 0.7 {
		t.Fatalf("drawn opacity at 100 ms of a linear 200 ms tween: %v", op)
	}
	if _, ok := u.bus.find("anim-done"); ok {
		t.Fatal("done fired before the tween's 200 ms")
	}
	u.clk.Advance(150 * time.Millisecond)
	u.loop.RunUntilIdle()
	if _, ok := u.bus.find("anim-done"); !ok {
		t.Fatal("done did not fire after the tween's 200 ms")
	}
	if op := drawnOpacity(u, "fs"); op != 0 {
		t.Fatalf("drawn opacity at the end: %v", op)
	}
}

// drawnOpacity is the opacity the element's node draws (its drawn prop), 1 when none is drawn.
func drawnOpacity(u *uiRig, world string) float64 {
	n, _ := u.findNode(world, "e:hp")
	if n == nil {
		return -1
	}
	d, _ := n.Props["drawn"].(map[string]ui.Value)
	op, ok := d["opacity"].(float64)
	if !ok {
		return 1
	}
	return op
}

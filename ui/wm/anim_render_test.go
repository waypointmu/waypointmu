// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

// TestDrawnValuesReachTheNode: a stepped tween's drawn values are in the element's node in the
// window tree, and geometry goes into the layout.
func TestDrawnValuesReachTheNode(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	e := w.Elements()
	c := &animClk{now: time.Unix(1000, 0)}
	e.SetAnimClock(c.clock())
	mustEl(t, e, "engine", "label", "hp", "", map[string]ui.Value{"text": "HP"})
	if _, err := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0, "x": 40.0}, TweenOpts{MS: 200, Ease: "linear"}); err != nil {
		t.Fatal(err)
	}
	c.advance(e, 100*time.Millisecond)
	n := treeNode(t, w, mainWinFor("engine"), "e:hp")
	if n == nil {
		t.Fatal("no node for hp")
	}
	drawnProps, _ := n.Props["drawn"].(map[string]ui.Value)
	if op, _ := drawnProps["opacity"].(float64); op != 0.5 {
		t.Fatalf("node drawn opacity at 100 ms: %v (props %v)", drawnProps, n.Props)
	}
	if n.Layout.X != "20px" {
		t.Fatalf("node x at 100 ms: %q", n.Layout.X)
	}
}

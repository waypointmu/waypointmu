// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"testing"
	"time"
)

// A head narrower or lower than the game's floor resolves; it used to loop for ever.
func TestResolveASmallHeadEnds(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, size := range [][2]float64{{38, 30}, {80, 6}, {10, 4}} {
			var panels []PanelInput
			for _, e := range []string{"left", "right", "bottom"} {
				panels = append(panels, PanelInput{Key: e, Proposal: Proposal{Surface: Dock, Edge: e}})
			}
			Resolve(Head{W: size[0], H: size[1], Front: "gui"}, nil, panels, ResolveOptions{})
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Resolve did not return")
	}
}

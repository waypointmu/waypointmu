// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// TestMudletGeyserLayer draws the tree lang/lua/mudlet builds for a small Geyser UI (a gauge, a
// styled label with a click callback, a miniconsole; testdata/mudlet-geyser.json is written by
// that package's TestGeyserOnTheWindowManager -update) as wpmu would: a borderless layer over
// the game text.
func TestMudletGeyserLayer(t *testing.T) {
	b, err := os.ReadFile("testdata/mudlet-geyser.json")
	must(t, err)
	var root ui.Node
	must(t, json.Unmarshal(b, &root))
	m, _ := newWM(t, 80, 24)
	_, err = m.OpenWindow("mudlet:w", wm.WindowSpec{ID: "mudlet", Surface: wm.Float, At: &wm.Point{X: "0", Y: "0"},
		Size: wm.Size{W: "100%", H: "100%"}, Snap: new(bool)}, &root)
	must(t, err)
	sc, err := SceneFromWM(m, "tui")
	must(t, err)
	buf, targets := Compose(sc)
	golden(t, "mudlet_geyser_80x24.txt", buf.String())

	// the layer is transparent: a cell no element covers is not drawn
	var mudletRows, drawn int
	for y := range buf.H {
		for x := range buf.W {
			c := buf.At(x, y)
			if c.Window == "mudlet" {
				drawn++
				mudletRows = max(mudletRows, y)
			}
		}
	}
	if drawn == 0 || drawn >= buf.W*buf.H/2 {
		t.Fatalf("drawn cells %d of %d", drawn, buf.W*buf.H)
	}
	// the label's background and the gauge's colours reach the cells
	if c := buf.At(10, 0); !c.HasBG || c.BG != (display.RGB{R: 0, G: 0, B: 0x50}) {
		t.Fatalf("title cell %+v", c)
	}
	if c := buf.At(50, 0); !c.HasBG || c.BG != (display.RGB{R: 0xc0}) {
		t.Fatalf("gauge front cell %+v", c)
	}
	if c := buf.At(78, 0); !c.HasBG || c.BG != (display.RGB{R: 0x40}) {
		t.Fatalf("gauge back cell %+v", c)
	}
	// the label with a click callback is a target
	found := false
	for _, tg := range targets {
		if tg.Node == "w:title" && tg.Events[0] == "click" {
			found = true
		}
	}
	if !found {
		t.Fatalf("title is not a click target: %+v", targets)
	}
}

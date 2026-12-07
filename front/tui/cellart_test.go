// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func TestCellArt(t *testing.T) {
	var root ui.Node
	if err := json.Unmarshal([]byte(`{"id":"c","widget":"canvas","props":{"alt":"art","cells":[
	  {"cols":4,"rows":1,"parts":[{"x":0,"y":0,"lines":[[["tiny"]]]}]},
	  {"cols":12,"rows":2,"parts":[
	    {"x":0,"y":0,"lines":[[["BIG\u001b[2J\u009b\u0007","#ff0000","#000000",9],["|"]],[2,["clipped-at-the-grid"]],[["below"]]]},
	    {"x":-100000,"y":1e300,"lines":[[["gone"]]]}, 7, {"lines":[[[], 1e300, ["x"]], "no"]}]}]},
	  "children":[{"id":"f","widget":"label","props":{"text":"fallback"}}]}`), &root); err != nil {
		t.Fatal(err)
	}
	draw := func(w, h int) string {
		res, err := ui.Solve(&root, float64(w), float64(h), ui.Nominal, "tui")
		if err != nil {
			t.Fatal(err)
		}
		c := &composer{b: NewBuffer(w, h)}
		c.node("w", &root, res, Rect{0, 0, w, h})
		for _, cell := range c.b.Cells {
			if cell.R != 0 && cell.R < 0x20 || cell.R >= 0x7f && cell.R <= 0x9f {
				t.Fatalf("a control reached the buffer: %q", cell.R)
			}
		}
		return c.b.String()
	}
	// the largest that fits, centred, clipped to its own size
	got := draw(16, 3)
	if !strings.Contains(got, "  BIG[2J   |") || !strings.Contains(got, "    clipped-at  ") || strings.Contains(got, "below") || strings.Contains(got, "fallback") {
		t.Fatalf("%q", got)
	}
	if got := draw(8, 3); !strings.Contains(got, "  tiny  ") || strings.Contains(got, "fallback") {
		t.Fatalf("%q", got)
	}
	// none fits
	if got := draw(3, 3); !strings.Contains(got, "fal") || strings.Contains(got, "tin") {
		t.Fatalf("%q", got)
	}
}

// A widget anchored to a part stands in that part's cells over the drawing; a terminal without
// character art draws the children as they are.
func TestCellArtAnchored(t *testing.T) {
	var root ui.Node
	if err := json.Unmarshal([]byte(`{"id":"c","widget":"canvas","props":{"viewBox":[0,0,100,40],"boxes":{"gauge":[50,20,40,10]},
	  "cells":[{"cols":10,"rows":4,"parts":[{"x":0,"y":0,"lines":[[["HULL"]]]}]}]},
	  "children":[{"id":"a","widget":"label","layout":{"anchor":"gauge"},"props":{"text":"42%"}},
	    {"id":"f","widget":"label","props":{"text":"fallback"}}]}`), &root); err != nil {
		t.Fatal(err)
	}
	draw := func(noArt bool) []string {
		res, err := ui.Solve(&root, 10, 4, ui.Nominal, "tui")
		if err != nil {
			t.Fatal(err)
		}
		c := &composer{b: NewBuffer(10, 4), noArt: noArt}
		c.node("w", &root, res, Rect{0, 0, 10, 4})
		return strings.Split(c.b.String(), "\n")
	}
	got := draw(false)
	if !strings.HasPrefix(got[0], "HULL") || got[2] != "     42%  " || strings.Contains(strings.Join(got, ""), "fallb") {
		t.Fatalf("%q", got)
	}
	if got := strings.Join(draw(true), ""); strings.Contains(got, "HULL") || !strings.Contains(got, "fallback") {
		t.Fatalf("%q", got)
	}
}

// No widget's text reaches the terminal as a control sequence.
func TestBufferDropsControls(t *testing.T) {
	b := NewBuffer(20, 1)
	b.Text(0, 0, 20, "a\x1b]0;t\x07\u009b‮b\tc\r\n", Style{})
	if got := strings.TrimRight(b.String(), " \n"); got != "a]0;tb c" {
		t.Fatalf("%q", got)
	}
}

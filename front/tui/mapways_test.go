// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

func mapMush(mode string, links bool) *ui.Node {
	room := func(id string, x, y float64, sides float64) ui.Value {
		return map[string]ui.Value{"id": id, "x": x, "y": y, "z": 0.0, "name": "Room " + id, "material": "floor", "sides": sides}
	}
	var ls []ui.Value
	if links {
		ls = []ui.Value{
			map[string]ui.Value{"id": "1|2", "from": "1", "to": "2", "dir": "s"},
			map[string]ui.Value{"id": "2|3", "from": "2", "to": "3", "dir": "TF", "named": true, "label": "TF"},
		}
	}
	return &ui.Node{Props: map[string]ui.Value{
		"rooms":   []ui.Value{room("1", 0, 0, 16), room("2", 0, 4, 1), room("3", 3, 2, 0)},
		"links":   ls,
		"markers": []ui.Value{map[string]ui.Value{"id": "you", "kind": "you", "room": "2"}},
		"view":    map[string]ui.Value{"mode": mode, "zoom": 1.0, "fit": mode == "tiles"},
	}}
}

func TestMapviewDrawsCorridorsAndNamedExits(t *testing.T) {
	for _, mode := range []string{"nodes", "plain", "tiles"} {
		draw := func(links bool) string {
			b := drawMap(mapMush(mode, links), 70, 36, MapTier{Depth: display.Depth256, UTF8: true})
			if b == nil {
				t.Fatalf("%s: not drawn", mode)
			}
			return b.String()
		}
		with, without := draw(true), draw(false)
		t.Logf("%s:\n%s", mode, with)
		if !strings.Contains(with, "TF") || strings.Contains(without, "TF") {
			t.Errorf("%s: the exit's name is not on the map with its link, or is without it", mode)
		}
		if !strings.Contains(with, "·") {
			t.Errorf("%s: no dotted line", mode)
		}
		if strings.Count(with, "│") <= strings.Count(without, "│") {
			t.Errorf("%s: no corridor", mode)
		}
	}
}

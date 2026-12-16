// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

func mapPartNode(mode string, fit bool, xs ...int) *ui.Node {
	var rooms []ui.Value
	for _, x := range xs {
		rooms = append(rooms, map[string]ui.Value{"id": fmt.Sprint(x), "x": float64(x), "y": 0.0, "z": 0.0, "terrain": "floor"})
	}
	return &ui.Node{ID: "m", Widget: "mapview", Props: map[string]ui.Value{"role": "map", "alt": "", "rooms": rooms,
		"markers": []ui.Value{map[string]ui.Value{"id": "you", "room": fmt.Sprint(xs[0])}},
		"view":    map[string]ui.Value{"mode": mode, "follow": "you", "fit": fit, "zoom": 2.0, "z": 0.0, "x": float64(xs[0]), "y": 0.0}}}
}

func mapPartCells(t *testing.T, n *ui.Node, w, h int) (string, *Buffer) {
	t.Helper()
	b := NewBuffer(w, h)
	c := &composer{b: b, mapT: &MapTier{Depth: display.Depth24, UTF8: true}}
	r := Rect{W: w, H: h}
	if !c.paintMap(centredMap(n, r), r) {
		t.Fatalf("%dx%d: no map drawn", w, h)
	}
	var s strings.Builder
	for i, cell := range b.Cells {
		if i > 0 && i%w == 0 {
			s.WriteByte('\n')
		}
		if cell.R == 0 {
			s.WriteByte(' ')
		} else {
			s.WriteRune(cell.R)
		}
	}
	return s.String(), b
}

// However small the box, the map part shows the room the player is in.
func TestMapPartShowsCurrentRoomInAnyBox(t *testing.T) {
	for _, mode := range []string{"nodes", "plain", "tiles"} {
		for _, fit := range []bool{true, false} {
			for _, size := range [][2]int{{3, 1}, {4, 2}, {5, 2}, {8, 3}, {12, 4}, {20, 7}, {32, 9}, {44, 9}, {32, 36}, {70, 9}} {
				for _, xs := range [][]int{{0}, {0, -1}, {0, -1, -2, -3}} {
					if s, _ := mapPartCells(t, mapPartNode(mode, fit, xs...), size[0], size[1]); !strings.ContainsRune(s, '@') {
						t.Errorf("%s fit=%v rooms %v in %dx%d: the current room is not drawn\n%s", mode, fit, xs, size[0], size[1], s)
					}
				}
			}
		}
	}
}

// A floor room at x=-1 is a room in the tiles view as it is in the nodes view.
func TestMapPartTilesDrawsWestRoom(t *testing.T) {
	s, _ := mapPartCells(t, mapPartNode("tiles", true, 0, -1), 44, 9)
	if !strings.ContainsRune(s, '╭') || !strings.ContainsRune(s, '┏') || strings.IndexRune(s, '╭') > strings.IndexRune(s, '@') {
		t.Fatalf("want the current room and a room west of it:\n%s", s)
	}
}

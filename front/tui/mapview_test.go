// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

// mapTown is a 30-room town in the shape the mapper sends: six columns by five rows, grass and
// forest in the north, streets through the middle, sand and water in the south, a few walls,
// a closed door, a locked door, stairs, an unmapped exit and markers.
func mapTown(mode string) *ui.Node {
	ground := []string{
		"forest forest grass grass hills rock",
		"forest grass grass street hills rock",
		"street street street street street street",
		"floor floor grass street sand sand",
		"floor floor sand street water water",
	}
	type edge struct{ a, b int }
	shut := map[edge]int{
		{0, 6}: 0, {1, 2}: 0, {4, 10}: 0, {7, 8}: 0, {9, 10}: 0, {18, 19}: 0, {19, 20}: 0, {20, 26}: 0,
		{22, 28}: 0, {13, 19}: 0, {16, 22}: 0, {3, 4}: 0, {24, 25}: 0,
		{12, 18}: 2, {17, 23}: 3, {25, 26}: 2,
	}
	side := func(a, b int) int {
		if b < a {
			a, b = b, a
		}
		if k, ok := shut[edge{a, b}]; ok {
			return k
		}
		return 1
	}
	var rooms, links []ui.Value
	for i := range 30 {
		x, y := i%6, i/6
		mat := strings.Fields(ground[y])[x]
		exits, doors := map[string]ui.Value{}, map[string]ui.Value{}
		sides := 0
		for k, dir := range mapCardinal {
			nx, ny := x+mapDirs[dir][0], y+mapDirs[dir][1]
			if nx < 0 || ny < 0 || nx > 5 || ny > 4 {
				continue
			}
			j := ny*6 + nx
			s := side(i, j)
			sides |= s << (2 * k)
			if s == 0 {
				continue
			}
			exits[dir] = fmt.Sprint(j)
			if s > 1 {
				doors[dir] = []string{"", "", "closed", "locked"}[s]
			}
			if j > i {
				links = append(links, map[string]ui.Value{"id": fmt.Sprintf("%d|%d", i, j), "from": fmt.Sprint(i), "to": fmt.Sprint(j), "dir": dir})
			}
		}
		name, label := fmt.Sprintf("Room %d", i), ""
		switch i {
		case 15:
			name = "Market Square"
			exits["u"] = "99"
		case 27:
			exits["d"] = "98"
		case 5:
			exits["e"] = ""
			sides |= 1 << 2
		case 6:
			label = "i"
		}
		rooms = append(rooms, map[string]ui.Value{"id": fmt.Sprint(i), "x": float64(x), "y": float64(y), "z": 0.0,
			"name": name, "area": "Midgaard", "material": mat, "sides": float64(sides), "exits": exits, "doors": doors, "label": label})
	}
	// a room on the floor above must not be drawn
	rooms = append(rooms, map[string]ui.Value{"id": "99", "x": 3.0, "y": 2.0, "z": 1.0, "name": "Bell Tower"})
	mark := func(id, room, symbol string) ui.Value {
		return map[string]ui.Value{"id": id, "room": room, "symbol": symbol}
	}
	return &ui.Node{ID: "m", Widget: "mapview", Props: map[string]ui.Value{
		"alt": "Map of Midgaard", "rooms": rooms, "links": links,
		"view":      map[string]ui.Value{"mode": mode, "z": 0.0, "follow": "you"},
		"highlight": map[string]ui.Value{"ids": []ui.Value{"16", "17"}},
		"markers": []ui.Value{mark("you", "15", "marker.you"), mark("group", "14", "marker.party"), mark("players", "9", "marker.player"),
			mark("rat", "28", "marker.hostile"), mark("baker", "12", "marker.shop")},
	}}
}

func drawMap(n *ui.Node, w, h int, t MapTier) *Buffer {
	c := &composer{b: NewBuffer(w, h), mapT: &t}
	if !c.paintMap(n, Rect{W: w, H: h}) {
		return nil
	}
	return c.b
}

var mapTiers = []struct {
	name string
	t    MapTier
}{
	{"truecolour", MapTier{Depth: display.Depth24, UTF8: true}},
	{"256", MapTier{Depth: display.Depth256, UTF8: true}},
	{"16", MapTier{Depth: display.Depth16, UTF8: true}},
	{"vt100", MapTier{Depth: display.DepthMono, UTF8: true, Box: true}},
	{"ascii", MapTier{Depth: display.DepthMono}},
}

func TestMapviewGolden(t *testing.T) {
	for _, tier := range mapTiers {
		for _, mode := range []string{"nodes", "plain", "tiles"} {
			t.Run(tier.name+"/"+mode, func(t *testing.T) {
				if MapviewCapability(tier.t, mode).As != mode {
					t.Skip("drawn as another mode")
				}
				b := drawMap(mapTown(mode), 80, 24, tier.t)
				if b == nil {
					t.Fatal("no map drawn")
				}
				r := NewRenderer(nil, display.Caps{Depth: tier.t.Depth, UTF8: tier.t.UTF8})
				var sb strings.Builder
				r.diff(&sb, nil, b)
				name := "mapview_" + tier.name + "_" + mode
				golden(t, name+".txt", b.String())
				if tier.t.Depth > display.DepthMono {
					golden(t, name+".ansi", sb.String())
				}
				if !tier.t.UTF8 {
					for _, ch := range b.String() {
						if ch > 0x7e {
							t.Fatalf("%q on an ASCII terminal", ch)
						}
					}
				}
				if dir := os.Getenv("MAPVIEW_SAMPLES"); dir != "" {
					os.WriteFile(filepath.Join(dir, name+".txt"), []byte(b.String()+"\n"), 0o644)
					if tier.t.Depth > display.DepthMono {
						var rows strings.Builder
						for y := range b.H {
							for x := range b.W {
								c := b.At(x, y)
								if !c.Cont {
									rows.WriteString(r.sgr(c))
									rows.WriteRune(c.R)
								}
							}
							rows.WriteString("\x1b[0m\n")
						}
						os.WriteFile(filepath.Join(dir, name+".ans"), []byte(rows.String()), 0o644)
					}
				}
			})
		}
	}
}

func TestMapviewCapability(t *testing.T) {
	tui := func(depth int, utf8 bool, term string) MapTier {
		c := display.Caps{Frontend: display.TUI, Depth: depth, UTF8: utf8}
		c.Term.Name = term
		return MapTierFor(c)
	}
	for _, c := range []struct {
		t        MapTier
		mode, as string
	}{
		{tui(display.Depth24, true, "xterm"), "nodes", "nodes"},
		{tui(display.Depth24, true, "xterm"), "tiles", "tiles"},
		{tui(display.Depth256, true, "xterm"), "rpg", "tiles"},
		{tui(display.Depth16, true, "linux"), "tiles", "plain"},
		{tui(display.Depth256, false, "xterm"), "tiles", "plain"},
		{tui(display.DepthMono, true, "vt100"), "rpg", "plain"},
		{tui(display.DepthMono, false, "dumb"), "", "nodes"},
		{MapTier{Reader: true}, "nodes", ""},
		{MapTierFor(display.Caps{Frontend: display.Headless}), "plain", ""},
	} {
		got := MapviewCapability(c.t, c.mode)
		if got.As != c.as || got.Draws != (c.as != "") {
			t.Errorf("%+v %q: got %+v, want %q", c.t, c.mode, got, c.as)
		}
	}
}

func TestMapviewCameraAndFloor(t *testing.T) {
	full := mapTiers[0].t
	// a widget too small for the town still has the current room in it
	for _, size := range [][2]int{{24, 8}, {13, 5}, {50, 17}} {
		b := drawMap(mapTown("nodes"), size[0], size[1], full)
		if b == nil || !strings.Contains(b.String(), "@") {
			t.Fatalf("%v: the current room is not in view", size)
		}
	}
	n := mapTown("nodes")
	n.Props["view"] = map[string]ui.Value{"z": 1.0, "x": 3.0, "y": 2.0}
	b := drawMap(n, 80, 24, full)
	if s := b.String(); !strings.Contains(s, "Floor 1") || strings.Contains(s, "@") || strings.Count(s, "╭") != 1 {
		t.Fatalf("floor 1:\n%s", s)
	}
	// nothing is written outside the widget
	c := &composer{b: NewBuffer(100, 40)}
	c.b.Clip(Rect{10, 5, 60, 20})
	c.paintMap(mapTown("plain"), Rect{10, 5, 60, 20})
	for y := range 40 {
		for x := range 100 {
			if !(Rect{10, 5, 60, 20}).contains(x, y) && c.b.At(x, y).R != ' ' {
				t.Fatalf("a cell at %d,%d outside the widget", x, y)
			}
		}
	}
}

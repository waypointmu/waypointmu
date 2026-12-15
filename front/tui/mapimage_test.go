// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/display"
)

func TestMapviewImage(t *testing.T) {
	tier := MapTier{Depth: display.Depth24, UTF8: true, Images: "kitty", CellW: 8, CellH: 16}
	b := drawMap(mapTown("tiles"), 80, 24, tier)
	if len(b.Images) != 1 {
		t.Fatalf("%d pictures, want 1", len(b.Images))
	}
	im := &b.Images[0]
	if im.Rect != (Rect{Y: 1, W: 80, H: 23}) || !im.Visible(b) {
		t.Fatalf("picture at %+v, visible %v", im.Rect, im.Visible(b))
	}
	if got := im.Image().Bounds(); got.Dx() != 80*8 || got.Dy() != 23*16 {
		t.Fatalf("picture is %v", got)
	}
	for proto, start := range map[string]string{"kitty": "\x1b_Ga=T,f=100,q=2,C=1,i=7,c=80,r=23,", "iterm": "\x1b]1337;File=inline=1;", "sixel": "\x1bP0;1;0q\"1;1;640;368"} {
		if s := im.Sequence(proto, 7); !strings.HasPrefix(s, start) {
			t.Errorf("%s: %.60q", proto, s)
		}
	}
	// the key is the picture's: the same map again has the same one
	if again := drawMap(mapTown("tiles"), 80, 24, tier); again.Images[0].Key != im.Key {
		t.Errorf("key changed without a change: %s, %s", im.Key, again.Images[0].Key)
	}
	// anything drawn over a cell of it hides it
	b.stamp("menu", "")
	b.Set(10, 10, 'x', Style{})
	if im.Visible(b) {
		t.Error("visible under another window")
	}
	// no picture without a protocol, or in the other views
	for _, c := range []struct {
		t    MapTier
		mode string
	}{{mapTiers[0].t, "tiles"}, {tier, "plain"}, {tier, "nodes"}} {
		if b := drawMap(mapTown(c.mode), 80, 24, c.t); len(b.Images) != 0 {
			t.Errorf("%+v %s: a picture", c.t, c.mode)
		}
	}
}

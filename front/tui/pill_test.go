// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func TestButtonsArePillsUnlessPlain(t *testing.T) {
	n := &ui.Node{Widget: "button", Props: map[string]ui.Value{"text": "north"}}
	draw := func(c *composer) *Buffer {
		c.b = NewBuffer(20, 1)
		c.paint("w", n, Rect{X: 0, Y: 0, W: 9, H: 1})
		return c.b
	}
	b := draw(&composer{p: palette{}})
	if got := b.String(); strings.Contains(got, "[") || !strings.Contains(got, "north") {
		t.Fatalf("pill: %q", got)
	}
	idle := pillStyle(pillIdle)
	for _, x := range []int{0, 8} {
		if ce := b.At(x, 0); !ce.HasBG || ce.BG != idle.BG {
			t.Fatalf("cell %d is not filled", x)
		}
	}
	if b.At(9, 0).HasBG {
		t.Fatal("drawn past the button")
	}
	if h := draw(&composer{p: palette{}, pointed: true, px: 8}); h.At(0, 0).BG != pillStyle(pillHover).BG {
		t.Fatal("no hover colour")
	}
	if got := draw(&composer{p: palette{}, noArt: true}).String(); !strings.Contains(got, "[ north ]") {
		t.Fatalf("plain: %q", got)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"image/color"
	"testing"
)

func TestHalfBlocks(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	img.SetNRGBA(0, 0, color.NRGBA{10, 20, 30, 255})
	img.SetNRGBA(0, 1, color.NRGBA{40, 50, 60, 255})
	img.SetNRGBA(1, 2, color.NRGBA{1, 2, 3, 255})
	cols, rows, cells := HalfBlocks(img)
	if cols != 2 || rows != 2 || len(cells) != 4 {
		t.Fatalf("size %d x %d (%d cells)", cols, rows, len(cells))
	}
	if c := cells[0]; !c.UpperSet || !c.LowerSet || c.Upper != [3]uint8{10, 20, 30} || c.Lower != [3]uint8{40, 50, 60} {
		t.Fatalf("cell 0: %+v", c)
	}
	if c := cells[1]; c.UpperSet || c.LowerSet {
		t.Fatalf("a transparent cell is drawn: %+v", c)
	}
	if c := cells[3]; !c.UpperSet || c.LowerSet {
		t.Fatalf("odd last row: %+v", c)
	}
}

func TestIndex256(t *testing.T) {
	for _, tc := range []struct {
		c    [3]uint8
		want int
	}{{[3]uint8{0, 0, 0}, 16}, {[3]uint8{255, 255, 255}, 231}, {[3]uint8{255, 0, 0}, 196}, {[3]uint8{128, 128, 128}, 244}} {
		if got := Index256(tc.c); got != tc.want {
			t.Errorf("%v: %d, want %d", tc.c, got, tc.want)
		}
	}
}

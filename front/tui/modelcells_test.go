// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/waypointmu/waypointmu/display"
)

// A 2x4 picture: rows 0-1 red over blue, rows 2-3 green over white. Two cells: the first is red over blue, the second
// green over white.
func TestModelCellsAreHalfBlocks(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 4))
	for x := 0; x < 2; x++ {
		img.Set(x, 0, color.NRGBA{255, 0, 0, 255})
		img.Set(x, 1, color.NRGBA{0, 0, 255, 255})
		img.Set(x, 2, color.NRGBA{0, 255, 0, 255})
		img.Set(x, 3, color.NRGBA{255, 255, 255, 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	c := &composer{b: NewBuffer(4, 3)}
	if !c.drawModelCells(buf.Bytes(), Rect{0, 0, 4, 3}) {
		t.Fatal("a PNG was not drawn")
	}
	cell := c.b.At(0, 0)
	if cell.R != '▀' || cell.FG != (display.RGB{R: 255}) || cell.BG != (display.RGB{B: 255}) {
		t.Fatalf("cell 0: %+v", cell)
	}
	cell = c.b.At(1, 1)
	if cell.R != '▀' || cell.FG != (display.RGB{G: 255}) || cell.BG != (display.RGB{R: 255, G: 255, B: 255}) {
		t.Fatalf("cell 1,1: %+v", cell)
	}
	if c.drawModelCells([]byte("not a picture"), Rect{0, 0, 4, 3}) {
		t.Fatal("bytes that are not a PNG were drawn")
	}
}

// The picture is clipped to the box: a 2-cell-wide box takes only two columns.
func TestModelCellsAreClipped(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	c := &composer{b: NewBuffer(6, 2)}
	c.drawModelCells(buf.Bytes(), Rect{0, 0, 2, 1})
	if c.b.At(2, 0).R == '▀' {
		t.Fatal("a cell outside the box was written")
	}
}

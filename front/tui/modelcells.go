// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"bytes"
	"image"
	"image/png"
	"strconv"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui/mud3d"
)

// A 3D view (a mud3d node's picture, drawn by the engine) is shown as half-block cells: each cell is an upper half
// block whose foreground is the picture's upper pixel and background its lower one (mud3d.HalfBlocks). The picture is
// asked for at the width of the box, so one picture column is one cell column.

// pictureName is the node's picture with the width the box needs (the engine's pictures take &w=).
func pictureName(name string, r Rect) string {
	return name + "&w=" + strconv.Itoa(r.W)
}

// drawModelCells draws a picture (PNG bytes) into the top-left of r. It reports false when the bytes are not a PNG.
func (c *composer) drawModelCells(pic []byte, r Rect) bool {
	img, err := png.Decode(bytes.NewReader(pic))
	if err != nil {
		return false
	}
	cols, rows, cells := mud3d.HalfBlocks(toNRGBA(img))
	for y := 0; y < min(rows, r.H); y++ {
		for x := 0; x < min(cols, r.W); x++ {
			cell := cells[y*cols+x]
			var st Style
			switch {
			case cell.UpperSet && cell.LowerSet:
				st = Style{FG: rgbOf3(cell.Upper), HasFG: true, BG: rgbOf3(cell.Lower), HasBG: true}
				c.b.Set(r.X+x, r.Y+y, '▀', st)
			case cell.UpperSet:
				c.b.Set(r.X+x, r.Y+y, '▀', Style{FG: rgbOf3(cell.Upper), HasFG: true})
			case cell.LowerSet:
				c.b.Set(r.X+x, r.Y+y, '▄', Style{FG: rgbOf3(cell.Lower), HasFG: true})
			}
		}
	}
	return true
}

func rgbOf3(c [3]uint8) display.RGB { return display.RGB{R: c[0], G: c[1], B: c[2]} }

func toNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok {
		return n
	}
	b := img.Bounds()
	out := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out
}

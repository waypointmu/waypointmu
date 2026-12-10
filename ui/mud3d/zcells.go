// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import "image"

// Terminal cells from a drawing. A character cell is about twice as tall as it is wide, so a cell holds two square
// pixels, one over the other: drawn as the upper half block with the top pixel as its foreground and the bottom pixel
// as its background. A picture w pixels wide and 2h pixels tall is w x h cells. This is only the conversion; the
// terminal front end decides how many colours a cell may use (see ZCell.Index256 for the 256-colour fall-back).

// ZCell is one cell: the colour of its upper pixel and of its lower one. A pixel that was not drawn (transparent)
// has Alpha false, and the terminal shows its own background there.
type ZCell struct {
	Upper, Lower       [3]uint8
	UpperSet, LowerSet bool
}

// HalfBlocks cuts a picture into cells, cols = width and rows = (height+1)/2. Pixels with alpha below 128 count as
// not drawn.
func HalfBlocks(img *image.NRGBA) (cols, rows int, cells []ZCell) {
	if img == nil {
		return 0, 0, nil
	}
	b := img.Bounds()
	cols, rows = b.Dx(), (b.Dy()+1)/2
	cells = make([]ZCell, cols*rows)
	px := func(x, y int) (c [3]uint8, ok bool) {
		if y >= b.Dy() {
			return c, false
		}
		i := img.PixOffset(b.Min.X+x, b.Min.Y+y)
		p := img.Pix[i : i+4]
		return [3]uint8{p[0], p[1], p[2]}, p[3] >= 128
	}
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			cell := &cells[r*cols+c]
			cell.Upper, cell.UpperSet = px(c, 2*r)
			cell.Lower, cell.LowerSet = px(c, 2*r+1)
		}
	}
	return cols, rows, cells
}

// Index256 is the nearest colour of the xterm 256-colour palette's 6x6x6 cube (16..231) or its grey ramp (232..255).
func Index256(c [3]uint8) int {
	q := func(v uint8) int { return (int(v)*5 + 127) / 255 }
	r, g, b := q(c[0]), q(c[1]), q(c[2])
	cube := 16 + 36*r + 6*g + b
	lv := [6]int{0, 95, 135, 175, 215, 255}
	dist := func(a, b [3]int) int {
		d := 0
		for i := range a {
			x := a[i] - b[i]
			d += x * x
		}
		return d
	}
	cc := [3]int{int(c[0]), int(c[1]), int(c[2])}
	dc := dist(cc, [3]int{lv[r], lv[g], lv[b]})
	avg := (cc[0] + cc[1] + cc[2]) / 3
	gi := max(0, min(23, (avg-8+5)/10))
	gv := 8 + 10*gi
	if dist(cc, [3]int{gv, gv, gv}) < dc {
		return 232 + gi
	}
	return cube
}

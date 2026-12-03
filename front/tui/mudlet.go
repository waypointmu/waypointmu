// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"path"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
)

// Mudlet's windows on the cell grid (docs/design/14 "UI", the terminal column):
//
//   - A "layer" window (Mudlet's main window) has no border and no fill: only what its elements
//     draw covers the game text under it, so a host composites the cells whose Window is set.
//     Its inset margins (setBorderTop, ...) are painted in the border colour when one is set.
//   - Labels: the stylesheet's background (alpha blended over black; alpha 0 is transparent),
//     border (box drawing, rounded when it has a radius, double for double), colour, bold,
//     italic and underline; the text's runs with their own colours; horizontal and vertical
//     alignment. Font families and sizes are ignored (every font is the cell), as are padding,
//     margins and hover styles. An image shows as its file name in brackets, dimmed, where no
//     text covers it (front ends that can draw images do it themselves).
//   - Consoles: their lines as styled runs on the console's background, the last lines that fit,
//     wrapped at the box edge.

// rgbOf converts a qss colour to a cell colour, blending alpha over black.
func rgbOf(c *qss.Color) (display.RGB, bool) {
	if c == nil || c.A == 0 {
		return display.RGB{}, false
	}
	a := uint16(c.A)
	return display.RGB{R: uint8(uint16(c.R) * a / 255), G: uint8(uint16(c.G) * a / 255), B: uint8(uint16(c.B) * a / 255)}, true
}

func styleOf(st qss.Style) Style {
	out := Style{}
	if c, ok := rgbOf(st.Fg); ok {
		out.FG, out.HasFG = c, true
	}
	if c, ok := rgbOf(st.Bg); ok {
		out.BG, out.HasBG = c, true
	}
	if st.Bold {
		out.Attr |= Bold
	}
	if st.Italic {
		out.Attr |= Italic
	}
	if st.Under {
		out.Attr |= Underline
	}
	return out
}

// runStyle is a run's style over base (a run's own colours win; its flags add).
func runStyle(r qss.Run, base Style) Style {
	st := base
	if c, ok := rgbOf(r.Fg); ok {
		st.FG, st.HasFG = c, true
	}
	if c, ok := rgbOf(r.Bg); ok {
		st.BG, st.HasBG = c, true
	}
	if r.Bold {
		st.Attr |= Bold
	}
	if r.Italic {
		st.Attr |= Italic
	}
	if r.Under {
		st.Attr |= Underline
	}
	if r.Strike {
		st.Attr |= Strike
	}
	return st
}

// isLayer reports a window whose root is a transparent layer.
func isLayer(root *ui.Node) bool { return root != nil && root.Widget == "layer" }

// layerInset paints a layer's reserved margins in its colour (Mudlet's setBorderColor).
func (c *composer) layerInset(n *ui.Node, r Rect) {
	bg, _ := n.Props["bg"].(string)
	inset, _ := n.Props["inset"].(map[string]ui.Value)
	col, ok := qss.ParseColor(bg)
	if bg == "" || !ok || inset == nil {
		return
	}
	cells := func(k string, cell float64) int {
		v, _ := inset[k].(float64)
		if v <= 0 {
			return 0
		}
		return int(v/cell + 0.5)
	}
	t, rt, b, l := cells("top", ui.Nominal.CellH), cells("right", ui.Nominal.CellW), cells("bottom", ui.Nominal.CellH), cells("left", ui.Nominal.CellW)
	rgb, _ := rgbOf(&col)
	st := Style{BG: rgb, HasBG: true}
	c.b.Fill(Rect{r.X, r.Y, r.W, t}, ' ', st)
	c.b.Fill(Rect{r.X, r.Y + r.H - b, r.W, b}, ' ', st)
	c.b.Fill(Rect{r.X, r.Y + t, l, r.H - t - b}, ' ', st)
	c.b.Fill(Rect{r.X + r.W - rt, r.Y + t, rt, r.H - t - b}, ' ', st)
}

// mudletLabel paints a label that carries a style, runs or an image (a Mudlet label). It reports
// false for a plain catalogue label.
func (c *composer) mudletLabel(n *ui.Node, r Rect) (string, bool) {
	_, hasStyle := n.Props["style"]
	_, hasRuns := n.Props["runs"]
	img, _ := n.Props["image"].(string)
	if !hasStyle && !hasRuns && img == "" {
		return "", false
	}
	st := qss.StyleFrom(n.Props["style"])
	base := styleOf(st)
	if base.HasBG {
		c.b.Fill(r, ' ', Style{BG: base.BG, HasBG: true})
	}
	inner := r
	// a border takes a whole cell on each side, so it is drawn only on labels of at least 3 x 3
	// cells; smaller ones keep their room for the text
	if bd := st.Border; bd != nil && bd.Width > 0 && bd.Style != "none" && r.W >= 3 && r.H >= 3 {
		bs := Style{BG: base.BG, HasBG: base.HasBG}
		if col, ok := rgbOf(bd.Color); ok {
			bs.FG, bs.HasFG = col, true
		} else {
			bs.FG, bs.HasFG = base.FG, base.HasFG
		}
		c.boxBorder(r, bd, bs)
		inner = Rect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}
	}
	var lines [][]qss.Run
	if list, ok := n.Props["runs"].([]ui.Value); ok {
		for _, l := range list {
			lines = append(lines, qss.RunsFrom(l))
		}
	} else if s := str(n, "text"); s != "" {
		for _, l := range strings.Split(s, "\n") {
			lines = append(lines, []qss.Run{{Text: l}})
		}
	}
	text := ""
	for _, l := range lines {
		for _, run := range l {
			text += run.Text
		}
	}
	if strings.TrimSpace(text) == "" && img != "" && inner.W > 2 {
		label := "[" + path.Base(img) + "]"
		ist := base
		ist.Attr |= Dim
		x := inner.X + max((inner.W-TextWidth(label))/2, 0)
		c.b.Text(x, inner.Y+inner.H/2, inner.W, label, ist)
		return label, true
	}
	if inner.W < 1 || inner.H < 1 {
		return text, true
	}
	align, _ := n.Props["align"].(string)
	valign, _ := n.Props["valign"].(string)
	// wrap each line at the box width, keeping runs
	var rows [][]qss.Run
	for _, l := range lines {
		rows = append(rows, wrapRuns(l, inner.W)...)
	}
	top := inner.Y
	switch valign {
	case "middle", "":
		top += max((inner.H-len(rows))/2, 0)
	case "bottom":
		top += max(inner.H-len(rows), 0)
	}
	for i, row := range rows {
		y := top + i
		if y >= inner.Y+inner.H {
			break
		}
		w := 0
		for _, run := range row {
			w += TextWidth(run.Text)
		}
		x := inner.X
		switch align {
		case "center":
			x += max((inner.W-w)/2, 0)
		case "right":
			x += max(inner.W-w, 0)
		}
		for _, run := range row {
			x += c.textOver(x, y, inner.X+inner.W-x, run.Text, runStyle(run, base))
		}
	}
	return text, true
}

// textOver writes s like Buffer.Text, keeping the background already drawn under each cell when
// st has none (a label's text over the labels below it, as Mudlet's transparent labels show).
func (c *composer) textOver(x, y, maxW int, s string, st Style) int {
	if st.HasBG {
		return c.b.Text(x, y, maxW, s, st)
	}
	used := 0
	for _, r := range s {
		w := RuneWidth(r)
		if w == 0 {
			continue
		}
		if used+w > maxW {
			break
		}
		cs := st
		if under := c.b.At(x+used, y); under.HasBG {
			cs.BG, cs.HasBG = under.BG, true
		}
		c.b.Set(x+used, y, r, cs)
		used += w
	}
	return used
}

// boxBorder draws a border in a label's style: rounded with a radius, double for double.
func (c *composer) boxBorder(r Rect, bd *qss.Border, st Style) {
	h, v, tl, tr, bl, br := '─', '│', '┌', '┐', '└', '┘'
	switch {
	case bd.Style == "double":
		h, v, tl, tr, bl, br = '═', '║', '╔', '╗', '╚', '╝'
	case bd.Width >= 3:
		h, v, tl, tr, bl, br = '━', '┃', '┏', '┓', '┗', '┛'
	case bd.Radius > 0:
		tl, tr, bl, br = '╭', '╮', '╰', '╯'
	}
	if bd.Style == "dashed" || bd.Style == "dotted" {
		h, v = '┄', '┆'
	}
	for x := r.X + 1; x < r.X+r.W-1; x++ {
		c.b.Set(x, r.Y, h, st)
		c.b.Set(x, r.Y+r.H-1, h, st)
	}
	for y := r.Y + 1; y < r.Y+r.H-1; y++ {
		c.b.Set(r.X, y, v, st)
		c.b.Set(r.X+r.W-1, y, v, st)
	}
	c.b.Set(r.X, r.Y, tl, st)
	c.b.Set(r.X+r.W-1, r.Y, tr, st)
	c.b.Set(r.X, r.Y+r.H-1, bl, st)
	c.b.Set(r.X+r.W-1, r.Y+r.H-1, br, st)
}

// wrapRuns breaks a line of runs into rows at most w cells wide (at spaces when it can).
func wrapRuns(line []qss.Run, w int) [][]qss.Run {
	if w <= 0 {
		return nil
	}
	type rc struct {
		r   rune
		run int
	}
	var cs []rc
	for i, run := range line {
		for _, r := range run.Text {
			cs = append(cs, rc{r, i})
		}
	}
	if len(cs) == 0 {
		return [][]qss.Run{nil}
	}
	var rows [][]qss.Run
	emit := func(part []rc) {
		var row []qss.Run
		for _, x := range part {
			if n := len(row); n > 0 && row[n-1].Link == line[x.run].Link && sameRunStyle(row[n-1], line[x.run]) {
				row[n-1].Text += string(x.r)
				continue
			}
			nr := line[x.run]
			nr.Text = string(x.r)
			row = append(row, nr)
		}
		rows = append(rows, row)
	}
	for len(cs) > 0 {
		width, cut, lastSpace := 0, len(cs), -1
		for i, x := range cs {
			rw := RuneWidth(x.r)
			if width+rw > w {
				cut = i
				break
			}
			width += rw
			if x.r == ' ' {
				lastSpace = i
			}
		}
		if cut < len(cs) && lastSpace > 0 {
			cut = lastSpace
		}
		if cut == 0 {
			cut = 1
		}
		emit(cs[:cut])
		cs = cs[cut:]
		for len(cs) > 0 && cs[0].r == ' ' {
			cs = cs[1:]
		}
	}
	return rows
}

func sameRunStyle(a, b qss.Run) bool {
	eq := func(x, y *qss.Color) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	return eq(a.Fg, b.Fg) && eq(a.Bg, b.Bg) && a.Bold == b.Bold && a.Italic == b.Italic && a.Under == b.Under && a.Strike == b.Strike
}

// mudletConsole paints a console whose lines are runs or that has its own background (a Mudlet
// miniconsole or user window). It reports false for a plain catalogue console.
func (c *composer) mudletConsole(n *ui.Node, r Rect) bool {
	bgS, hasBg := n.Props["bg"].(string)
	list, _ := n.Props["lines"].([]ui.Value)
	styled := hasBg
	for _, l := range list {
		if _, ok := l.([]ui.Value); ok {
			styled = true
			break
		}
	}
	if !styled {
		return false
	}
	base := Style{FG: display.RGB{R: 192, G: 192, B: 192}, HasFG: true}
	if col, ok := qss.ParseColor(bgS); ok && hasBg {
		if rgb, ok := rgbOf(&col); ok {
			base.BG, base.HasBG = rgb, true
		}
	}
	c.b.Fill(r, ' ', base)
	// stamps: each line's arrival time in a gutter before it ("hh:mm:ss.zzz "), blank on the rows
	// a wrapped line continues on
	stamps, _ := n.Props["stamps"].(bool)
	times, _ := n.Props["times"].([]ui.Value)
	const gutter = len("15:04:05.000 ")
	width := r.W
	if stamps && r.W > gutter+1 {
		width = r.W - gutter
	} else {
		stamps = false
	}
	var rows [][]qss.Run
	for i, l := range list {
		var runs []qss.Run
		switch v := l.(type) {
		case []ui.Value:
			runs = qss.RunsFrom(v)
		case string:
			runs = []qss.Run{{Text: v}}
		}
		wrapped := wrapRuns(runs, width)
		if stamps {
			stamp := strings.Repeat(" ", gutter)
			if i < len(times) {
				if ms, ok := times[i].(float64); ok && ms > 0 {
					stamp = time.UnixMilli(int64(ms)).Format("15:04:05.000 ")
				}
			}
			for j := range wrapped {
				g := strings.Repeat(" ", gutter)
				if j == 0 {
					g = stamp
				}
				wrapped[j] = append([]qss.Run{{Text: g}}, wrapped[j]...)
			}
			if len(wrapped) == 0 {
				wrapped = [][]qss.Run{{{Text: stamp}}}
			}
		}
		rows = append(rows, wrapped...)
	}
	start := max(len(rows)-r.H, 0)
	for i, row := range rows[start:] {
		x := r.X
		for _, run := range row {
			x += c.b.Text(x, r.Y+i, r.X+r.W-x, run.Text, runStyle(run, base))
		}
	}
	return true
}

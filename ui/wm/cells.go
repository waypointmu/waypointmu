// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"math"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
)

// RenderCells draws a head's arrangement as plain text, one rune per cell: frames, window boxes
// with titles, and each leaf widget's text in the box the layout solver gave it. It is a check
// of the terminal form (cell placement, tiling, docking, degradation of LCARS shapes to block
// characters), used by golden tests; front/tui is the real renderer.
func (w *WM) RenderCells(headID string) (string, error) {
	a, views, frame, err := w.Views(headID)
	if err != nil {
		return "", err
	}
	h := w.heads[headID]
	W, H := int(h.W), int(h.H)
	g := newGrid(W, H)
	lcars := w.Theme().Shapes["elbow"] == "lcars"
	if frame != nil {
		drawFrame(g, frame, a, lcars)
	}
	for _, v := range views {
		r := v.Box
		inner := r
		boxed := !(v.Window == ConsoleID && v.Surface == Tile && frame != nil && lcars)
		if boxed {
			g.box(r, v.Title, v.Surface == Overlay || v.Surface == Fullscreen)
			inner = Rect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}
		}
		if inner.W < 1 || inner.H < 1 {
			continue
		}
		g.clear(inner)
		res, err := ui.Solve(v.Root, inner.W, inner.H, ui.Nominal, h.Front)
		if err != nil {
			return "", err
		}
		drawNode(g, v.Root, res, inner, lcars)
	}
	return g.String(), nil
}

type grid struct {
	w, h  int
	cells [][]rune
}

func newGrid(w, h int) *grid {
	g := &grid{w: w, h: h, cells: make([][]rune, h)}
	for i := range g.cells {
		g.cells[i] = []rune(strings.Repeat(" ", w))
	}
	return g
}

func (g *grid) set(x, y int, r rune) {
	if x >= 0 && y >= 0 && x < g.w && y < g.h {
		g.cells[y][x] = r
	}
}

func (g *grid) text(x, y, maxW int, s string) {
	i := 0
	for _, r := range s {
		if i >= maxW {
			break
		}
		g.set(x+i, y, r)
		i++
	}
}

func (g *grid) clear(r Rect) {
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			g.set(x, y, ' ')
		}
	}
}

func (g *grid) box(r Rect, title string, heavy bool) {
	x0, y0, x1, y1 := int(r.X), int(r.Y), int(r.X+r.W)-1, int(r.Y+r.H)-1
	if x1 <= x0 || y1 <= y0 {
		return
	}
	hz, vt, tl, tr, bl, br := '─', '│', '╭', '╮', '╰', '╯'
	if heavy {
		hz, vt, tl, tr, bl, br = '━', '┃', '┏', '┓', '┗', '┛'
	}
	g.clear(r)
	for x := x0 + 1; x < x1; x++ {
		g.set(x, y0, hz)
		g.set(x, y1, hz)
	}
	for y := y0 + 1; y < y1; y++ {
		g.set(x0, y, vt)
		g.set(x1, y, vt)
	}
	g.set(x0, y0, tl)
	g.set(x1, y0, tr)
	g.set(x0, y1, bl)
	g.set(x1, y1, br)
	if title != "" {
		g.text(x0+2, y0, x1-x0-3, " "+title+" ")
	}
}

func (g *grid) String() string {
	var b strings.Builder
	for _, row := range g.cells {
		b.WriteString(strings.TrimRight(string(row), " "))
		b.WriteByte('\n')
	}
	return b.String()
}

func str(n *ui.Node, keys ...string) string {
	for _, k := range keys {
		if v, ok := n.Props[k]; ok && v != nil {
			return ui.Format(v)
		}
	}
	return ""
}

// fill substitutes {name} with the frame's vars.
func fill(s string, vars map[string]ui.Value) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{"+k+"}", ui.Format(v))
	}
	return s
}

func listText(v ui.Value) []string {
	l, _ := v.([]ui.Value)
	out := make([]string, 0, len(l))
	for _, it := range l {
		switch x := it.(type) {
		case map[string]ui.Value:
			for _, k := range []string{"label", "text", "name", "title"} {
				if s, ok := x[k]; ok {
					out = append(out, ui.Format(s))
					break
				}
			}
		default:
			out = append(out, ui.Format(x))
		}
	}
	return out
}

func drawFrame(g *grid, f *ui.Node, a Arrangement, lcars bool) {
	vars, _ := f.Props["vars"].(map[string]ui.Value)
	fr, c := a.Frame, a.Content
	if !lcars {
		g.box(fr, "", false)
		return
	}
	left := int(c.X - fr.X)
	top := strings.Join(listText(f.Props["top"]), " ▀▀ ")
	bottom := strings.Join(listText(f.Props["bottom"]), "   ")
	y0, y1 := int(fr.Y), int(fr.Y+fr.H)-1
	for x := left; x < g.w; x++ {
		g.set(x, y0, '▀')
		g.set(x, y1, '▄')
	}
	if top != "" {
		g.text(left+2, y0, g.w-left-3, " "+fill(top, vars)+" ")
	}
	if bottom != "" {
		g.text(left+2, y1, g.w-left-3, " "+fill(bottom, vars)+" ")
	}
	if f.Props["log"] == true {
		pill := "[LOG - EXPAND]"
		if f.Props["expanded"] == true {
			pill = "[LOG - SHRINK]"
		}
		g.text(g.w-len([]rune(pill))-1, y1, len(pill), pill)
	}
	if left <= 0 {
		return
	}
	g.set(0, y0, '╭')
	g.set(0, y1, '╰')
	for x := 1; x < left-1; x++ {
		g.set(x, y0, '━')
		g.set(x, y1, '━')
	}
	g.set(left-1, y0, '╮')
	g.set(left-1, y1, '╯')
	for y := y0 + 1; y < y1; y++ {
		g.set(0, y, '┃')
		g.set(left-1, y, '┃')
	}
	cur := str(f, "current")
	row := y0 + 2
	if navs, ok := f.Props["nav"].([]ui.Value); ok {
		for _, nv := range navs {
			m, _ := nv.(map[string]ui.Value)
			label := ui.Format(m["label"])
			mark := ' '
			if cur != "" && ui.Format(m["show"]) == cur {
				mark = '◀'
			}
			pad := max(left-8-len([]rune(label)), 0)
			g.text(1, row, left-2, " ▐ "+label+strings.Repeat(" ", pad)+string(mark)+"▌")
			row++
		}
	}
}

func drawNode(g *grid, n *ui.Node, res ui.LayoutResult, origin Rect, lcars bool) {
	b, ok := res[n.ID]
	if !ok {
		return
	}
	x, y := int(origin.X)+b.Col, int(origin.Y)+b.Row
	cw, ch := b.Cols, b.Rows
	if cw <= 0 || ch <= 0 {
		return
	}
	put := func(row int, s string) {
		if row < ch {
			g.text(x, y+row, cw, s)
		}
	}
	switch n.Widget {
	case "console":
		lines := listText(n.Props["lines"])
		if len(lines) == 0 {
			lines = []string{"(game text)"}
		}
		start := max(len(lines)-ch, 0)
		for i, l := range lines[start:] {
			put(i, l)
		}
	case "label", "text", "heading", "badge", "rich", "notice":
		put(0, str(n, "text", "value", "template"))
	case "gauge", "meter":
		label := GaugeText(str(n, "label", "text"), n.Props)
		val, _ := toF(n.Props["value"])
		mx, ok := toF(n.Props["max"])
		if !ok || mx == 0 {
			mx = 100
		}
		frac := math.Max(0, math.Min(1, val/mx))
		pct := ui.Format(math.Round(frac*100)) + "%"
		barW := cw - len([]rune(label)) - len(pct) - 2
		if barW < 1 {
			put(0, label+" "+pct)
			break
		}
		eighths := int(math.Round(frac * float64(barW) * 8))
		bar := strings.Repeat("█", eighths/8)
		if r := eighths % 8; r > 0 {
			bar += string([]rune("▏▎▍▌▋▊▉")[r-1])
		}
		bar += strings.Repeat(" ", max(barW-len([]rune(bar)), 0))
		put(0, label+" "+bar+" "+pct)
	case "button":
		t := str(n, "text")
		if lcars {
			put(0, "▐ "+t+" ▌")
		} else {
			put(0, "[ "+t+" ]")
		}
	case "input", "cmdline":
		v := str(n, "value")
		if v == "" {
			v = str(n, "placeholder")
		}
		put(0, "> "+v)
	case "list", "bar-list", "table":
		for i, l := range listText(n.Props["rows"]) {
			mark := "  "
			if i == 0 {
				mark = "› "
			}
			put(i, mark+l)
		}
	case "tree":
		for i, l := range listText(n.Props["nodes"]) {
			mark := "  "
			if i == 0 {
				mark = "▸ "
			}
			put(i, mark+l)
		}
	case "editor":
		for i, l := range strings.Split(str(n, "value"), "\n") {
			put(i, l)
		}
	case "menubar":
		var parts []string
		for _, m := range listText(n.Props["menus"]) {
			parts = append(parts, strings.ReplaceAll(m, "&", ""))
		}
		put(0, " "+strings.Join(parts, "  "))
	case "statusbar":
		put(0, " "+strings.Join(listText(n.Props["segments"]), " │ "))
	case "radar":
		cx, cy := cw/2, ch/2
		rh := max(min(cw/4, ch/2-1), 1) // ring radius in rows; columns are twice as dense
		for _, d := range [][2]int{{-2 * rh, 0}, {2 * rh, 0}, {0, -rh}, {0, rh}} {
			if cx+d[0] >= 0 && cx+d[0] < cw && cy+d[1] >= 0 && cy+d[1] < ch {
				g.set(x+cx+d[0], y+cy+d[1], '·')
			}
		}
		g.set(x+cx, y+cy, '◉')
		if cs, ok := n.Props["contacts"].([]ui.Value); ok {
			put(ch-1, ui.Format(float64(len(cs)))+" contacts")
		}
	case "elbow":
		put(0, "▛▀▀")
	case "band":
		t := str(n, "text")
		put(0, "▀▀ "+t+" "+strings.Repeat("▀", max(cw-len([]rune(t))-4, 0)))
	case "image", "sprite", "scene", "canvas":
		put(0, "["+str(n, "alt")+"]")
	case "map", "mapview":
		put(0, "[map]")
	}
	for _, c := range n.Children {
		drawNode(g, c, res, origin, lcars)
	}
}

func toF(v ui.Value) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

// RenderTree draws one tree (a workspace, a window's contents) in a w x h cell box, as RenderCells
// draws window contents.
func RenderTree(root *ui.Node, w, h int, front string, lcars bool) (string, error) {
	g := newGrid(w, h)
	res, err := ui.Solve(root, float64(w), float64(h), ui.Nominal, front)
	if err != nil {
		return "", err
	}
	drawNode(g, root, res, Rect{0, 0, float64(w), float64(h)}, lcars)
	return g.String(), nil
}

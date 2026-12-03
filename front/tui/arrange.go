// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// The CMCP arranger: a window whose tree holds CMCP widgets (any "cmcp.<kind>" node, as the
// cmcp-0.2 extension translates a layout pack's screen) is laid out the way wpmu's native CMCP
// renderer arranges a pack's tree on a terminal (wpmu internal/cmcpui layout.go, "tree" mode),
// not with ui.Solve: a row whose children's minimum widths do not fit is stacked as a column
// (spec 6.13 reflow), a row of buttons wraps, the textport (the game's output) takes what the
// widgets above it do not need and keeps at least 8 rows or 35% of the head's height, the
// widgets are as tall as their content, the last ones are cut first when space is short (a row of
// controls last), and what does not fit is dropped, never drawn over a sibling. With the LCARS
// palette on a head of 28 rows or more the text pane gets the framed GAME OUTPUT panel.
//
// Sizes are CMCP abstract units (8 x 16 per cell; the extension writes them as "<n>px", which
// ui's nominal metrics make the same thing); the terminal variant (layout.tui, a pack's
// layout.cell hints) applies over the base layout, and its order sorts siblings.

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// cmcpMinTextRows and cmcpMinTextCols are the smallest usable text pane (spec 6.3).
const (
	cmcpMinTextRows = 4
	cmcpMinTextCols = 30
)

// isCmcpTree reports whether a window's tree is a CMCP screen (it holds a cmcp.* widget).
func isCmcpTree(n *ui.Node) bool {
	if n == nil {
		return false
	}
	if strings.HasPrefix(n.Widget, "cmcp.") {
		return true
	}
	for _, k := range n.Children {
		if isCmcpTree(k) {
			return true
		}
	}
	return false
}

type cmcpPlaced struct {
	n *ui.Node
	r Rect
}

// cmcpLayout is the arranger's result for one window.
type cmcpLayout struct {
	leaves []cmcpPlaced
	text   Rect // the text pane (inside the GAME OUTPUT panel when there is one)
	outer  Rect // the panel's ring, or the text pane when there is no panel
	hasTxt bool
	framed bool
	node   ui.NodeID // the textport's node
}

type cmcpArranger struct {
	leaves   []cmcpPlaced
	text     Rect
	textNode ui.NodeID
	hasTxt   bool
	noWeight bool
	need     int
}

// arrangeCmcp lays a CMCP tree out in r; headH is the head's height (the text pane keeps a share
// of it) and styled says whether the theme frames the text pane.
func arrangeCmcp(root *ui.Node, r Rect, headH int, styled bool) cmcpLayout {
	a := &cmcpArranger{need: max(8, headH*35/100)}
	a.arrange(root, r)
	out := cmcpLayout{leaves: a.leaves, text: a.text, outer: a.text, hasTxt: a.hasTxt, node: a.textNode}
	if a.hasTxt && styled && headH >= 28 && a.text.W > cmcpMinTextCols+2 && a.text.H > cmcpMinTextRows+2 {
		out.framed = true
		out.text = Rect{a.text.X + 1, a.text.Y + 1, a.text.W - 2, a.text.H - 2}
	}
	return out
}

// ---- the node's layout, as the native renderer reads a bound pack node ----

type cmcpLay struct {
	dir              string
	gap, pad, weight float64
	size             float64
	hasSize, hidden  bool
	order            int
}

func lengthUnits(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	s = strings.TrimSuffix(s, "px")
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

func cmcpLayOf(n *ui.Node) cmcpLay {
	l := n.Layout
	if o := l.TUI; o != nil {
		for _, f := range []struct{ dst, src *string }{{&l.Dir, &o.Dir}, {&l.W, &o.W}, {&l.H, &o.H}, {&l.Gap, &o.Gap}, {&l.Pad, &o.Pad}} {
			if *f.src != "" {
				*f.dst = *f.src
			}
		}
		if o.Weight != 0 {
			l.Weight = o.Weight
		}
		if o.Hidden {
			l.Hidden = true
		}
		if o.Order != 0 {
			l.Order = o.Order
		}
	}
	c := cmcpLay{dir: l.Dir, weight: l.Weight, hidden: l.Hidden, order: l.Order}
	if c.dir == "col" || c.dir == "column" {
		c.dir = ""
	}
	c.gap, _ = lengthUnits(l.Gap)
	c.pad, _ = lengthUnits(l.Pad)
	// a size runs along the parent's direction: the extension writes it as w in a row, h in a column
	if v, ok := lengthUnits(l.W); ok {
		c.size, c.hasSize = v, true
	} else if v, ok := lengthUnits(l.H); ok {
		c.size, c.hasSize = v, true
	}
	return c
}

func cellsX(u float64) int { return int(math.Ceil(u/8 - 1e-9)) }
func cellsY(u float64) int { return int(math.Ceil(u/16 - 1e-9)) }

func gapX(u float64) int {
	if u <= 0 {
		return 0
	}
	return max(1, int(math.Round(u/8)))
}

func gapY(u float64) int { return int(math.Round(u / 16)) }

func cmcpVisible(n *ui.Node) bool {
	if n == nil || cmcpLayOf(n).hidden {
		return false
	}
	if v, ok := n.Props["show_if"].(bool); ok && !v {
		return false
	}
	return true
}

// cmcpKids are a node's visible children in the terminal's order (a child without an order hint
// keeps its position as its key, as CMCP's binding sorts them).
func cmcpKids(n *ui.Node) []*ui.Node {
	var k []*ui.Node
	for _, c := range n.Children {
		if cmcpVisible(c) {
			k = append(k, c)
		}
	}
	key := make(map[*ui.Node]int, len(k))
	for i, c := range k {
		key[c] = i
		if o := cmcpLayOf(c).order; o != 0 {
			key[c] = o
		}
	}
	sort.SliceStable(k, func(i, j int) bool { return key[k[i]] < key[k[j]] })
	return k
}

func cmcpIsContainer(n *ui.Node) bool {
	for _, c := range n.Children {
		if cmcpVisible(c) {
			return true
		}
	}
	return false
}

// cmcpKind is the CMCP widget a node is ("textport", "label", ...), "" for an empty box.
func cmcpKind(n *ui.Node) string {
	if k, ok := strings.CutPrefix(n.Widget, "cmcp."); ok {
		return k
	}
	if n.Widget == "textport" {
		return "textport"
	}
	return ""
}

func cmcpIsText(n *ui.Node) bool { return cmcpKind(n) == "textport" && !cmcpIsContainer(n) }

func cmcpHasText(n *ui.Node) bool {
	if cmcpIsText(n) {
		return true
	}
	for _, c := range n.Children {
		if cmcpVisible(c) && cmcpHasText(c) {
			return true
		}
	}
	return false
}

func cmcpLeafSize(n *ui.Node) (int, int) {
	if cmcpKind(n) == "textport" || cmcpKind(n) == "" {
		return 10, 1
	}
	w, h, _ := CmcpNaturalSize(n)
	return w, h
}

func cmcpSmallControls(kids []*ui.Node) bool {
	for _, k := range kids {
		if cmcpIsContainer(k) {
			return false
		}
		switch cmcpKind(k) {
		case "button", "toggle", "label":
		default:
			return false
		}
	}
	return true
}

func cmcpMinWidth(n *ui.Node) int {
	l := cmcpLayOf(n)
	if cmcpIsContainer(n) {
		w := 0
		for i, k := range cmcpKids(n) {
			kw := cmcpMinWidth(k)
			if kl := cmcpLayOf(k); kl.hasSize && l.dir == "row" {
				kw = max(cellsX(kl.size), kw)
			}
			if l.dir == "row" {
				w += kw
				if i > 0 {
					w += gapX(l.gap)
				}
			} else {
				w = max(w, kw)
			}
		}
		return w + 2*cellsX(l.pad)
	}
	iw, _ := cmcpLeafSize(n)
	switch cmcpKind(n) {
	case "button", "toggle", "label":
		return iw
	case "textport":
		return 8
	case "table", "list", "bar-list", "contact-picker", "team-assigner", "log", "pad-diagram":
		return min(iw, 26)
	}
	return min(iw, 14)
}

func cmcpIntrinsic(n *ui.Node, w int) (int, int) {
	if !cmcpIsContainer(n) {
		return cmcpLeafSize(n)
	}
	l := cmcpLayOf(n)
	kids := cmcpKids(n)
	px, py := cellsX(l.pad), cellsY(l.pad)
	var iw, ih int
	dir := l.dir
	if dir == "row" && w > 0 && len(kids) > 1 && cmcpMinWidth(n) > w && cmcpSmallControls(kids) {
		x, lines := 0, 1
		for _, k := range kids {
			kw, _ := cmcpIntrinsic(k, w)
			if x > 0 && x+kw > w {
				x, lines = 0, lines+1
			}
			x += kw + gapX(l.gap)
		}
		return w, lines + 2*py
	}
	if dir == "row" && w > 0 && len(kids) > 1 && cmcpMinWidth(n) > w {
		dir = ""
	}
	switch dir {
	case "row":
		g := gapX(l.gap)
		for i, k := range kids {
			kw, kh := cmcpIntrinsic(k, w)
			if kl := cmcpLayOf(k); kl.hasSize {
				kw = cellsX(kl.size)
			}
			iw += kw
			if i > 0 {
				iw += g
			}
			ih = max(ih, kh)
		}
	case "stack", "grid":
		for _, k := range kids {
			kw, kh := cmcpIntrinsic(k, w)
			iw, ih = max(iw, kw), max(ih, kh)
		}
	default:
		g := gapY(l.gap)
		for i, k := range kids {
			kw, kh := cmcpIntrinsic(k, w)
			if kl := cmcpLayOf(k); kl.hasSize {
				kh = cellsY(kl.size)
			}
			ih += kh
			if i > 0 {
				ih += g
			}
			iw = max(iw, kw)
		}
	}
	return iw + 2*px, ih + 2*py
}

func (a *cmcpArranger) arrange(n *ui.Node, r Rect) {
	if !cmcpVisible(n) || r.W <= 0 || r.H <= 0 {
		return
	}
	if !cmcpIsContainer(n) {
		switch cmcpKind(n) {
		case "textport":
			a.text, a.hasTxt, a.textNode = r, true, n.ID
		case "":
		default:
			a.leaves = append(a.leaves, cmcpPlaced{n, r})
		}
		return
	}
	l := cmcpLayOf(n)
	px, py := cellsX(l.pad), cellsY(l.pad)
	r = Rect{r.X + px, r.Y + py, r.W - 2*px, r.H - 2*py}
	kids := cmcpKids(n)
	switch l.dir {
	case "row":
		need, g := 0, gapX(l.gap)
		for i, k := range kids {
			w := 0
			if kl := cmcpLayOf(k); kl.hasSize {
				w = cellsX(kl.size)
			} else {
				w = cmcpMinWidth(k)
			}
			need += w
			if i > 0 {
				need += g
			}
		}
		switch {
		case need > r.W && len(kids) > 1 && cmcpSmallControls(kids):
			x, y := r.X, r.Y
			for _, k := range kids {
				kw, _ := cmcpIntrinsic(k, r.W)
				if x > r.X && x+kw > r.X+r.W {
					x, y = r.X, y+1
				}
				if y >= r.Y+r.H {
					break
				}
				a.arrange(k, Rect{x, y, min(kw, r.W), 1})
				x += kw + g
			}
		case need > r.W && len(kids) > 1:
			old := a.noWeight
			a.noWeight = true
			a.flow(kids, r, false, gapY(l.gap))
			a.noWeight = old
		default:
			a.flow(kids, r, true, g)
		}
	case "stack":
		for _, k := range kids {
			a.arrange(k, r)
		}
	case "grid":
		cols := max(n.Layout.Cols, 1)
		rows := (len(kids) + cols - 1) / cols
		if rows == 0 {
			return
		}
		cw, ch := r.W/cols, r.H/rows
		for i, k := range kids {
			a.arrange(k, Rect{r.X + (i%cols)*cw, r.Y + (i/cols)*ch, cw, ch})
		}
	default:
		a.flow(kids, r, false, gapY(l.gap))
	}
}

// flow lays kids along one axis (horizontal for a row): wpmu's native arranger, rule for rule.
func (a *cmcpArranger) flow(kids []*ui.Node, r Rect, horiz bool, gap int) {
	if len(kids) == 0 {
		return
	}
	total := r.H
	if horiz {
		total = r.W
	}
	ext := make([]int, len(kids))
	wt := make([]float64, len(kids))
	var fixed, wsum float64
	prot := -1
	for i, k := range kids {
		kl := cmcpLayOf(k)
		w := kl.weight
		if a.noWeight && !horiz {
			w = 0
		}
		switch {
		case kl.hasSize && !horiz && cmcpIsContainer(k) && kl.dir == "row" && cmcpMinWidth(k) > r.W:
			_, ih := cmcpIntrinsic(k, r.W)
			ext[i] = ih
		case kl.hasSize:
			if horiz {
				ext[i] = max(cellsX(kl.size), cmcpMinWidth(k))
			} else {
				ext[i] = cellsY(kl.size)
			}
		case w > 0:
			wt[i] = w
		case cmcpIsText(k):
			wt[i] = 1
		default:
			iw, ih := cmcpIntrinsic(k, r.W)
			if horiz {
				ext[i] = iw
			} else {
				ext[i] = ih
			}
		}
		if cmcpHasText(k) {
			prot = i
			if !horiz && wt[i] == 0 {
				ext[i] = max(ext[i], a.need)
			}
		}
		wsum += wt[i]
		fixed += float64(ext[i])
	}
	gaps := gap * (len(kids) - 1)
	if !horiz && prot >= 0 && cmcpIsText(kids[prot]) {
		// the text pane takes everything the widgets above it do not need
		fixed, wsum = 0, 0
		for i, k := range kids {
			wt[i] = 0
			if i == prot {
				ext[i] = 0
				continue
			}
			if !cmcpLayOf(k).hasSize {
				_, ih := cmcpIntrinsic(k, r.W)
				ext[i] = ih
			}
			fixed += float64(ext[i])
		}
		wt[prot], wsum = 1, 1
		over := int(fixed) + gaps + a.need - total
		// last child first, a row of small controls only when nothing else is left
		for _, protect := range []bool{false, true} {
			for i := len(kids) - 1; i >= 0 && over > 0; i-- {
				if i == prot || (cmcpIsContainer(kids[i]) && cmcpSmallControls(cmcpKids(kids[i]))) != protect {
					continue
				}
				cut := min(ext[i], over)
				ext[i] -= cut
				over -= cut
			}
		}
		fixed = 0
		for _, e := range ext {
			fixed += float64(e)
		}
	}
	avail := total - gaps - int(fixed)
	if avail < 0 {
		need := -avail
		for need > 0 {
			big := -1
			for i := range kids {
				if i != prot && wt[i] <= 0 && !cmcpIsContainer(kids[i]) && cmcpPicture(cmcpKind(kids[i])) && ext[i] > 6 && (big < 0 || ext[i] > ext[big]) {
					big = i
				}
			}
			if big < 0 {
				for i := range kids {
					if i != prot && wt[i] <= 0 && ext[i] > 1 && (big < 0 || ext[i] > ext[big]) {
						big = i
					}
				}
			}
			if big < 0 {
				break
			}
			ext[big]--
			need--
		}
		if need > 0 && prot >= 0 {
			cut := min(max(ext[prot]-1, 0), need)
			ext[prot] -= cut
		}
		avail = 0
	}
	if wsum > 0 {
		left, last := avail, -1
		for i := range kids {
			if wt[i] > 0 {
				last = i
			}
		}
		for i := range kids {
			if wt[i] <= 0 {
				continue
			}
			share := int(math.Floor(float64(avail) * wt[i] / wsum))
			if i == last {
				share = left
			}
			ext[i] = share
			left -= share
		}
	}
	pos, end := r.Y, r.Y+r.H
	if horiz {
		pos, end = r.X, r.X+r.W
	}
	for i, k := range kids {
		if pos >= end {
			break // no room left: what does not fit is dropped
		}
		ext[i] = min(ext[i], end-pos)
		kr := Rect{r.X, pos, r.W, ext[i]}
		if horiz {
			kr = Rect{pos, r.Y, ext[i], r.H}
		}
		a.arrange(k, kr)
		pos += ext[i] + gap
	}
}

func cmcpPicture(kind string) bool {
	switch kind {
	case "viewscreen", "radar", "scope", "schematic", "sector-map":
		return true
	}
	return false
}

// cmcpWindow draws a CMCP window's tree with the arranger (Compose's path for isCmcpTree).
func (c *composer) cmcpWindow(sc Scene, win string, root *ui.Node, inner Rect) {
	lay := arrangeCmcp(root, inner, int(sc.Head.H), c.p.lcars)
	for _, p := range lay.leaves {
		r := p.r.intersect(inner)
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		c.b.stamp(win, p.n.ID)
		old := c.b.Clip(r)
		label := c.paint(win, p.n, r)
		c.addTarget(win, p.n, r, label)
		c.b.Clip(old)
	}
	c.b.stamp(win, "")
	if lay.framed {
		c.gameOutput(lay.outer)
	}
}

// gameOutput draws the GAME OUTPUT panel's ring around the text pane.
func (c *composer) gameOutput(o Rect) {
	st := c.p.fg("primary")
	c.border(o, "", false, st)
	lab := c.p.block("primary")
	lab.Attr |= Bold
	c.b.Text(o.X+2, o.Y, o.W-4, " GAME OUTPUT ", lab)
}

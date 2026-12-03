// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// CMCP 0.2's widget vocabulary ("cmcp.<kind>" nodes: a layout pack's widgets as the cmcp-0.2
// extension translates them, the pack's own props plus their bound values) drawn in the same text
// form as wpmu's native CMCP renderer: section tabs, pill buttons, bars on a dark track, row
// lists with a scroll marker, tables, the contact picker and the damage-team assigner. The
// renderer is stateless: lists show their first rows (a log its newest), a picker no cursor.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// cmcpMaxListRows caps how tall a list asks to be: longer ones scroll inside their region.
const cmcpMaxListRows = 12

// cmcpBands is the rainbow pills and tabs take their colours from, in drawing order.
var cmcpBands = []string{"secondary", "tertiary", "quaternary", "accent", "primary", "info"}

// CmcpNaturalSize is the natural size in cells of a cmcp.* leaf in the terminal (the native
// renderer's leafSize), so a column of them stacks like the native screen. ok is false for
// widgets that are not CMCP's.
func CmcpNaturalSize(n *ui.Node) (w, h int, ok bool) {
	kind, ok := strings.CutPrefix(n.Widget, "cmcp.")
	if !ok {
		return 0, 0, false
	}
	p := func(k string) ui.Value { return n.Props[k] }
	labelRow := 0
	if cstr(p("label")) != "" {
		labelRow = 1
	}
	rows := func(k string) int { return min(len(rowMap(p(k))), cmcpMaxListRows) }
	switch kind {
	case "label":
		lines := strings.Split(cstr(p("text")), "\n")
		m := 0
		for _, l := range lines {
			m = max(m, TextWidth(l))
		}
		return m, len(lines), true
	case "bar", "gauge":
		return 24, 1, true
	case "graph":
		return 24, 3, true
	case "bar-list", "list", "log":
		return 30, max(rows("rows"), 1) + labelRow, true
	case "table":
		return 30, rows("rows") + 1, true
	case "button":
		return TextWidth(cstr(p("text"))) + 4, 1, true
	case "toggle":
		return TextWidth(cstr(p("text"))) + 5, 1, true
	case "slider":
		return 30, 1, true
	case "helm-controls":
		return 40, 8, true
	case "radar", "scope":
		return 31, 15, true
	case "viewscreen":
		return 40, 12, true
	case "schematic":
		return 36, 14, true
	case "contact-picker":
		return 34, rows("contacts") + 1, true
	case "group-picker":
		return 24, rows("groups") + 1, true
	case "team-assigner":
		n := min(max(len(rowMap(p("teams"))), len(asList(p("systems")))), cmcpMaxListRows)
		return 44, n + 3, true
	case "sector-map":
		return 40, 14, true
	case "portrait":
		return 16, 8, true
	case "pad-diagram":
		return 30, 8, true
	}
	return 10, 1, true
}

func init() { ui.NaturalSize = CmcpNaturalSize }

// cmcp draws one cmcp.* widget and returns its label for focus lists.
func (c *composer) cmcp(n *ui.Node, r Rect) string {
	kind := strings.TrimPrefix(n.Widget, "cmcp.")
	switch kind {
	case "label":
		return c.cmcpLabel(n, r)
	case "bar":
		c.cmcpBar(n, r)
		return cstr(n.Props["label"])
	case "gauge":
		c.cmcpGauge(n, r)
		return cstr(n.Props["label"])
	case "graph":
		c.cmcpGraph(n, r)
		return cstr(n.Props["label"])
	case "bar-list":
		c.cmcpRows(n, r, true)
	case "list", "log":
		c.cmcpRows(n, r, false)
	case "table":
		c.cmcpTable(n, r)
	case "button":
		return c.cmcpButton(n, r)
	case "toggle":
		on, _ := n.Props["value"].(bool)
		box := "[ ] "
		if on {
			box = "[x] "
		}
		c.b.Text(r.X, r.Y, r.W, box+cstr(n.Props["text"]), c.p.fg("text"))
		return cstr(n.Props["text"])
	case "slider":
		c.cmcpSlider(n, r)
		return cstr(n.Props["label"])
	case "helm-controls":
		c.cmcpHelm(n, r)
	case "radar", "scope":
		c.cmcpRadar(n, r)
	case "viewscreen":
		c.cmcpViewscreen(n, r)
	case "schematic":
		c.b.Text(r.X, r.Y, r.W, "[no schematic "+cstr(n.Props["sprite"])+"]", c.dim())
	case "contact-picker":
		c.cmcpContacts(n, r)
	case "group-picker":
		c.cmcpGroups(n, r)
	case "team-assigner":
		c.cmcpTeams(n, r)
	case "sector-map":
		c.cmcpSectorMap(n, r)
	case "portrait":
		face := []string{"  ▄▄▄▄▄  ", " █ ◉ ◉ █ ", " █  ▾  █ ", " █ ╰─╯ █ ", "  ▀▀▀▀▀  "}
		for i, l := range face {
			if i < r.H-1 {
				c.b.Text(r.X+max((r.W-9)/2, 0), r.Y+i, r.W, l, c.p.fg("accent"))
			}
		}
		c.b.Text(r.X, r.Y+min(len(face), r.H-1), r.W, cstr(n.Props["name"]), c.p.fg("text"))
	case "pad-diagram":
		c.cmcpPads(n, r)
	case "lights":
		// decorative and optional: nothing drawn
	default:
		c.b.Text(r.X, r.Y, r.W, "["+kind+"]", c.dim())
	}
	return kind
}

func (c *composer) dim() Style {
	st := c.p.fg("secondary")
	st.Attr |= Dim
	return st
}

func (c *composer) accentBold() Style {
	st := c.p.fg("accent")
	st.Attr |= Bold
	return st
}

// band is the next colour of the theme's rainbow (pills and tabs take one each).
func (c *composer) band() string {
	role := cmcpBands[c.pillN%len(cmcpBands)]
	c.pillN++
	return role
}

// ---- labels ----

// isTab says whether a label is a section heading: short, upper case, no value in it.
func isTab(s string) bool {
	if s == "" || TextWidth(s) > 28 || strings.ContainsAny(s, ":\n") || strings.Contains(s, " - ") || strings.Contains(s, "  ") {
		return false
	}
	return s == strings.ToUpper(s) && strings.IndexFunc(s, unicode.IsLetter) >= 0
}

func (c *composer) cmcpLabel(n *ui.Node, r Rect) string {
	st := c.p.fg("text")
	switch strings.ToLower(cstr(n.Props["style"])) {
	case "title", "heading":
		st = c.accentBold()
	case "dim":
		st = c.dim()
	case "alert":
		st = c.p.fg("alert")
	}
	txt := cstr(n.Props["text"])
	if c.p.lcars && isTab(txt) && r.H >= 1 {
		c.tab(txt, r)
		return txt
	}
	for i, ln := range strings.Split(txt, "\n") {
		if i >= r.H {
			break
		}
		c.b.Text(r.X, r.Y+i, r.W, ln, st)
	}
	return txt
}

// tab draws a section heading as a coloured tab with a thin rule running on to the edge.
func (c *composer) tab(txt string, r Rect) {
	role := c.band()
	edge := c.p.fg(role)
	n := TextWidth(txt) + 2
	c.b.Set(r.X, r.Y, '◖', edge)
	body := c.p.block(role)
	body.Attr |= Bold
	c.b.Text(r.X+1, r.Y, n, " "+txt+" ", body)
	c.b.Set(r.X+1+n, r.Y, '◗', edge)
	rule := c.p.fg(role)
	rule.Attr |= Dim
	for x := r.X + n + 3; x < r.X+r.W; x++ {
		c.b.Set(x, r.Y, '▔', rule)
	}
}

// ---- bars ----

var cmcpEighths = []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}

// bar draws a fractional bar of w cells: on LCARS a dark track ("  "), plain a shaded one ("░").
func (c *composer) bar(x, y, w int, frac float64, fill Style) {
	if w <= 0 {
		return
	}
	frac = math.Max(0, math.Min(1, frac))
	full := frac * float64(w)
	nf := int(full)
	part := int((full - float64(nf)) * 8)
	empty, track := '░', c.dim()
	if c.p.lcars {
		empty, track = ' ', c.p.fg("background")
	}
	for i := range w {
		switch {
		case i < nf:
			c.b.Set(x+i, y, '█', fill)
		case i == nf && part > 0:
			c.b.Set(x+i, y, cmcpEighths[part], fill)
		default:
			c.b.Set(x+i, y, empty, track)
		}
	}
}

func (c *composer) toneStyle(n *ui.Node, def string) Style {
	if t := cstr(n.Props["tone"]); t != "" {
		if role := toneRole[t]; role != "" {
			return c.p.fg(role)
		}
	}
	return c.p.fg(def)
}

func (c *composer) cmcpBar(n *ui.Node, r Rect) {
	v := numOr(n.Props["value"], 0)
	m := numOr(n.Props["max"], 100)
	frac := 0.0
	if m > 0 {
		frac = v / m
	}
	lab := cstr(n.Props["label"])
	txt := cstr(n.Props["text"])
	if txt == "" {
		txt = fmtNum(round1(v)) + "/" + fmtNum(round1(m))
	}
	lw := 0
	if lab != "" {
		lw = min(TextWidth(lab)+1, max(r.W/3, 6))
		c.b.Text(r.X, r.Y, lw-1, lab, c.p.fg("text"))
	}
	tw := TextWidth(txt) + 1
	bw := r.W - lw - tw
	if bw < 4 {
		tw, bw = 0, r.W-lw
	}
	fill := c.toneStyle(n, "accent")
	if c.p.lcars && cstr(n.Props["tone"]) == "" {
		fill = c.p.fg(c.band())
	}
	c.bar(r.X+lw, r.Y, bw, frac, fill)
	if tw > 0 {
		c.b.Text(r.X+r.W-tw+1, r.Y, tw-1, txt, c.p.fg("text"))
	}
}

func (c *composer) cmcpGauge(n *ui.Node, r Rect) {
	v, m := numOr(n.Props["value"], 0), numOr(n.Props["max"], 100)
	frac := 0.0
	if m > 0 {
		frac = v / m
	}
	pct := fmt.Sprintf("%3.0f%%", math.Max(0, math.Min(1, frac))*100)
	x := r.X
	if lab := cstr(n.Props["label"]); lab != "" {
		x += c.b.Text(x, r.Y, r.W/2, lab, c.p.fg("text")) + 1
	}
	c.b.Set(x, r.Y, '◖', c.dim())
	bw := r.X + r.W - x - 2 - len(pct) - 1
	role := "info"
	if frac < 0.5 {
		role = "accent"
	}
	if frac < 0.25 {
		role = "alert"
	}
	c.bar(x+1, r.Y, bw, frac, c.p.fg(role))
	c.b.Set(x+1+max(bw, 0), r.Y, '◗', c.dim())
	c.b.Text(x+max(bw, 0)+3, r.Y, len(pct), pct, c.p.fg("text"))
}

var cmcpBlocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// cmcpGraph draws the bound value's history: a list of samples, or one sample (the stateless
// renderer keeps no history of its own).
func (c *composer) cmcpGraph(n *ui.Node, r Rect) {
	var hist []float64
	if l := asList(n.Props["value"]); l != nil {
		for _, x := range l {
			if f, ok := cnum(x); ok {
				hist = append(hist, f)
			}
		}
	} else if f, ok := cnum(n.Props["value"]); ok {
		hist = []float64{f}
	}
	top := r.Y
	if lab := cstr(n.Props["label"]); lab != "" {
		c.b.Text(r.X, r.Y, r.W, lab, c.p.fg("text"))
		top++
	}
	h := r.Y + r.H - top
	if h <= 0 {
		return
	}
	lo, hi := numOr(n.Props["min"], 0), numOr(n.Props["max"], 100)
	if hi <= lo {
		hi = lo + 1
	}
	if len(hist) > r.W {
		hist = hist[len(hist)-r.W:]
	}
	for i, val := range hist {
		x := r.X + r.W - len(hist) + i
		lv := math.Max(0, math.Min(float64(h*8), (val-lo)/(hi-lo)*float64(h*8)))
		for row := range h {
			ch := cmcpBlocks[max(0, min(8, int(lv)-(h-1-row)*8))]
			if ch != ' ' {
				c.b.Set(x, top+row, ch, c.p.fg("accent"))
			}
		}
	}
}

func (c *composer) cmcpSlider(n *ui.Node, r Rect) {
	lo, hi := numOr(n.Props["min"], 0), numOr(n.Props["max"], 100)
	v := numOr(n.Props["value"], lo)
	x := r.X
	if lab := cstr(n.Props["label"]); lab != "" {
		x += c.b.Text(x, r.Y, r.W/3, lab, c.p.fg("text")) + 1
	}
	val := fmtNum(v)
	tw := len(val) + 1
	tw2 := r.X + r.W - x - tw - 2
	if tw2 < 3 {
		return
	}
	frac := 0.0
	if hi > lo {
		frac = (v - lo) / (hi - lo)
	}
	pos := int(math.Round(math.Max(0, math.Min(1, frac)) * float64(tw2-1)))
	c.b.Set(x, r.Y, '◀', c.dim())
	for i := range tw2 {
		if i == pos {
			c.b.Set(x+1+i, r.Y, '●', c.p.fg("accent"))
		} else {
			c.b.Set(x+1+i, r.Y, '─', c.dim())
		}
	}
	c.b.Set(x+1+tw2, r.Y, '▶', c.dim())
	c.b.Text(x+tw2+3, r.Y, tw, val, c.p.fg("text"))
}

// ---- buttons ----

func (c *composer) cmcpButton(n *ui.Node, r Rect) string {
	txt := cstr(n.Props["text"])
	dis := n.Props["enabled"] == false
	if !c.p.lcars {
		st := c.toneStyle(n, "accent")
		if dis {
			st = c.dim()
		}
		s := "[ " + txt + " ]"
		if TextWidth(s) > r.W {
			s = "[" + txt + "]"
		}
		c.b.Text(r.X, r.Y, r.W, s, st)
		return txt
	}
	role := c.band()
	switch strings.ToLower(cstr(n.Props["tone"])) {
	case "alert", "danger":
		role = "alert"
	case "warn":
		role = "accent"
	}
	edge, body := c.p.fg(role), c.p.block(role)
	body.Attr |= Bold
	if dis {
		edge, body = c.dim(), c.dim()
	}
	s := " " + txt + " "
	if TextWidth(s)+2 > r.W {
		rs := []rune(txt)
		s = " " + string(rs[:min(max(r.W-4, 0), len(rs))]) + " "
	}
	c.b.Set(r.X, r.Y, '◖', edge)
	w := c.b.Text(r.X+1, r.Y, TextWidth(s), s, body)
	c.b.Set(r.X+1+w, r.Y, '◗', edge)
	return txt
}

// ---- row widgets ----

func rowName(k string, v ui.Value) string {
	if m := asMap(v); m != nil {
		for _, f := range []string{"name", "title", "text"} {
			if s := cstr(m[f]); s != "" {
				return s
			}
		}
	}
	return k
}

// marker is a row's left mark: '*' for the bound selection.
func (c *composer) marker(n *ui.Node, k string) (rune, Style) {
	if s, ok := n.Props["selected"]; ok && s != nil && cstr(s) == k {
		return '*', c.p.fg("accent")
	}
	return ' ', c.p.fg("text")
}

// cmcpRows draws list, bar-list and log: the first rows (a log its newest), ▲ and ▼ at the right
// edge when there are more than fit.
func (c *composer) cmcpRows(n *ui.Node, r Rect, bars bool) {
	m, keys := rowMap(n.Props["rows"]), []string(nil)
	keys = sortedKeys(m)
	y := r.Y
	if lab := cstr(n.Props["label"]); lab != "" {
		c.b.Text(r.X, y, r.W, lab, c.accentBold())
		y++
	}
	h := r.Y + r.H - y
	log := n.Widget == "cmcp.log"
	if log {
		if mx := int(numOr(n.Props["max"], 0)); mx > 0 && len(keys) > mx {
			keys = keys[len(keys)-mx:]
		}
	}
	from, to := 0, min(len(keys), max(h, 0))
	if log && len(keys) > h && h > 0 {
		from, to = len(keys)-h, len(keys)
	}
	nw := 0
	for _, k := range keys {
		nw = max(nw, TextWidth(rowName(k, m[k])))
	}
	nw = min(nw, max(r.W/2, 8))
	for i := from; i < to; i++ {
		k := keys[i]
		yy := y + i - from
		mk, ma := c.marker(n, k)
		c.b.Set(r.X, yy, mk, ma)
		if bars {
			c.b.Text(r.X+2, yy, nw, rowName(k, m[k]), c.p.fg("text"))
			c.rowBar(r, yy, r.X+3+nw, m[k])
			continue
		}
		c.b.Text(r.X+2, yy, r.W-2, cmcpRowText(n, k, m[k]), c.p.fg("text"))
	}
	if len(keys) > to-from && r.W > 2 {
		c.b.Set(r.X+r.W-1, y, '▲', c.dim())
		c.b.Set(r.X+r.W-1, y+h-1, '▼', c.dim())
	}
}

func (c *composer) rowBar(r Rect, y, x int, v ui.Value) {
	mv := asMap(v)
	var frac float64
	txt := ""
	if _, ok := mv["pct"]; ok {
		p := numOr(mv["pct"], 0)
		frac, txt = p/100, fmtNum(p)+"%"
	} else {
		cur, mx := numOr(mv["cur"], 0), numOr(mv["max"], 0)
		if mx > 0 {
			frac = cur / mx
		}
		txt = fmtNum(round1(cur)) + "/" + fmtNum(round1(mx))
	}
	role := "info"
	if frac < 0.6 {
		role = "accent"
	}
	if frac < 0.3 {
		role = "alert"
	}
	tw := TextWidth(txt) + 1
	bw := r.X + r.W - x - tw
	if bw < 3 {
		bw, tw = r.X+r.W-x, 0
	}
	c.bar(x, y, bw, frac, c.p.fg(role))
	if tw > 0 {
		c.b.Text(x+bw+1, y, tw-1, txt, c.p.fg("text"))
	}
}

func cmcpRowText(n *ui.Node, k string, v ui.Value) string {
	mv := asMap(v)
	if mv == nil {
		return k + "  " + cstr(v)
	}
	if n.Widget == "cmcp.log" {
		return strings.TrimSpace(cstr(mv["from"]) + " " + cstr(mv["text"]))
	}
	if cols := asList(n.Props["columns"]); len(cols) > 0 {
		var p []string
		for _, col := range cols {
			p = append(p, cstr(valuePath(mv, cstr(asMap(col)["key"]))))
		}
		return strings.Join(p, "  ")
	}
	var p []string
	for _, f := range sortedKeys(mv) {
		if s := cstr(mv[f]); s != "" && f != "name" {
			p = append(p, f+"="+s)
		}
	}
	return rowName(k, v) + "  " + strings.Join(p, " ")
}

func valuePath(m map[string]ui.Value, p string) ui.Value {
	var cur ui.Value = m
	for part := range strings.SplitSeq(p, ".") {
		mm := asMap(cur)
		if mm == nil {
			return nil
		}
		cur = mm[part]
	}
	return cur
}

func (c *composer) cmcpTable(n *ui.Node, r Rect) {
	m := rowMap(n.Props["rows"])
	keys := sortedKeys(m)
	type col struct {
		key, title string
		w          int
	}
	var cs []col
	for _, cv := range asList(n.Props["columns"]) {
		cm := asMap(cv)
		k := cstr(cm["key"])
		if cm == nil {
			k = cstr(cv)
		}
		t := cstr(cm["title"])
		if t == "" {
			t = strings.ToUpper(k)
		}
		w := TextWidth(t)
		for _, rk := range keys {
			w = max(w, TextWidth(cstr(valuePath(asMap(m[rk]), k))))
		}
		cs = append(cs, col{k, t, min(w, 22)})
	}
	total := 2
	for _, cl := range cs {
		total += cl.w + 1
	}
	for total > r.W && len(cs) > 1 { // too wide: shorten the widest columns, then drop the last ones
		wi := 0
		for i, cl := range cs {
			if cl.w > cs[wi].w {
				wi = i
			}
		}
		if cs[wi].w > 11 {
			cs[wi].w--
			total--
			continue
		}
		total -= cs[len(cs)-1].w + 1
		cs = cs[:len(cs)-1]
	}
	x := r.X + 2
	for _, cl := range cs {
		if x < r.X+r.W {
			c.b.Text(x, r.Y, cl.w, cl.title, c.accentBold())
		}
		x += cl.w + 1
	}
	for i := 0; i < min(len(keys), max(r.H-1, 0)); i++ {
		k := keys[i]
		yy := r.Y + 1 + i
		mk, ma := c.marker(n, k)
		c.b.Set(r.X, yy, mk, ma)
		x := r.X + 2
		for _, cl := range cs {
			v := valuePath(asMap(m[k]), cl.key)
			if cl.key == "" || asMap(m[k]) == nil {
				v = m[k]
			}
			c.b.Text(x, yy, cl.w, cstr(v), c.p.fg("text"))
			x += cl.w + 1
		}
	}
}

// contactKeys lists the contacts nearest first.
func contactKeys(m map[string]ui.Value) []string {
	keys := sortedKeys(m)
	sort.SliceStable(keys, func(i, j int) bool {
		return numOr(asMap(m[keys[i]])["distance_m"], math.MaxFloat64) < numOr(asMap(m[keys[j]])["distance_m"], math.MaxFloat64)
	})
	return keys
}

func (c *composer) iff(iff string) Style {
	switch iff {
	case "":
		return c.p.fg("text")
	case "friend", "friendly":
		return c.p.fg("info")
	case "hostile", "enemy":
		return c.p.fg("alert")
	case "neutral":
		return c.p.fg("quaternary")
	}
	return c.p.fg("accent")
}

func (c *composer) cmcpContacts(n *ui.Node, r Rect) {
	m := rowMap(n.Props["contacts"])
	keys := contactKeys(m)
	for i := 0; i < min(len(keys), r.H); i++ {
		k := keys[i]
		ct := asMap(m[k])
		mk, ma := c.marker(n, k)
		c.b.Set(r.X, r.Y+i, mk, ma)
		line := fmt.Sprintf("%-3s %-16s %-7s %s", k, cstr(ct["name"]), cstr(ct["bearing"]), cstr(ct["distance_text"]))
		c.b.Text(r.X+2, r.Y+i, r.W-2, line, c.iff(cstr(ct["iff"])))
	}
	if len(keys) == 0 {
		c.b.Text(r.X, r.Y, r.W, "no contacts", c.dim())
	}
}

func (c *composer) cmcpGroups(n *ui.Node, r Rect) {
	m := rowMap(n.Props["groups"])
	keys := sortedKeys(m)
	for i := 0; i < min(len(keys), r.H); i++ {
		k := keys[i]
		g := asMap(m[k])
		mk, ma := c.marker(n, k)
		c.b.Set(r.X, r.Y+i, mk, ma)
		c.b.Text(r.X+2, r.Y+i, r.W-2, fmt.Sprintf("%-2s %-14s", k, cstr(g["name"])), c.p.fg("text"))
		c.rowBar(r, r.Y+i, r.X+2+17, map[string]ui.Value{"pct": g["pct"]})
	}
}

// cmcpTeams draws the damage-team assigner: the teams beside (or, narrow, above) the systems they
// can be assigned to, and the key hint on the last row.
func (c *composer) cmcpTeams(n *ui.Node, r Rect) {
	teams := rowMap(n.Props["teams"])
	tk := sortedKeys(teams)
	sys := asList(n.Props["systems"])
	hdr := c.accentBold()
	lw := max(r.W/2, 16)
	stack := r.W < 44
	sx, sy := r.X+lw, r.Y
	rows := r.H - 2
	if stack {
		lw = r.W
		nt := min(len(tk), max((r.H-3)/2, 1))
		rows = nt
		sx, sy = r.X, r.Y+nt+1
	}
	c.b.Text(r.X, r.Y, lw, "TEAMS", hdr)
	if stack {
		c.b.Text(sx, sy, r.W, "ASSIGN TO", hdr)
	} else {
		c.b.Text(sx, sy, r.W-lw, "ASSIGN TO", hdr)
	}
	for i := 0; i < min(len(tk), max(rows, 0)); i++ {
		t := asMap(teams[tk[i]])
		c.b.Set(r.X, r.Y+1+i, ' ', c.p.fg("text"))
		c.b.Text(r.X+2, r.Y+1+i, lw-2, fmt.Sprintf("T%-2s crew %-3s %s", tk[i], cstr(t["crew"]), cstr(t["assign"])), c.p.fg("text"))
	}
	for i, s := range sys {
		if sy+1+i >= r.Y+r.H-1 {
			break
		}
		c.b.Set(sx, sy+1+i, ' ', c.p.fg("text"))
		c.b.Text(sx+2, sy+1+i, r.X+r.W-sx-2, cstr(s), c.p.fg("text"))
	}
	c.b.Text(r.X, r.Y+r.H-1, r.W, "Enter: choose a team", c.dim())
}

// ---- pictures and controls ----

func (c *composer) cmcpHelm(n *ui.Node, r Rect) {
	y := r.Y
	c.b.Text(r.X, y, r.W, "HELM CONTROLS", c.accentBold())
	y++
	warp := asMap(n.Props["warp"])
	now := fmt.Sprintf("now: bearing %s  speed %s m/s  warp %s", cstr(n.Props["bearing"]), fmtNum(round1(numOr(n.Props["speed_mps"], 0))), fmtNum(numOr(warp["factor"], 0)))
	c.b.Text(r.X, y, r.W, now, c.dim())
	y++
	br := asMap(n.Props["bearing"])
	az, mark := numOr(br["az"], 0), numOr(br["mark"], 0)
	sel := "none (select a contact)"
	if s := n.Props["selected"]; s != nil {
		sel = "contact " + cstr(s)
	}
	row := func(ev, label, val, hint string) {
		if y >= r.Y+r.H {
			return
		}
		st := c.p.fg("text")
		if _, ok := n.On[ev]; !ok {
			st = c.dim()
		}
		c.b.Text(r.X+2, y, r.W-2, fmt.Sprintf("%-10s %-8s %s", label, val, hint), st)
		y++
	}
	row("heading", "azimuth", fmtNum(az), fmt.Sprintf("Left/Right %s, +/- 1, Enter sends heading", fmtNum(numOr(n.Props["step_deg"], 5))))
	row("heading", "mark", fmtNum(mark), "elevation -90..90, Enter sends heading")
	row("speed", "speed %", "0", "Left/Right 10, Enter sends speed")
	row("warp", "warp", fmtNum(numOr(warp["factor"], 0)), "Left/Right 1, +/- 0.1, Enter sends warp")
	row("engage", "engage", "impulse", "Left/Right chooses, Enter engages")
	row("stop", "[ STOP ]", "", "all stop")
	row("course", "[ COURSE ]", "", sel)
	row("dock", "[ DOCK ]", "", sel)
	row("undock", "[ UNDOCK ]", "", "")
}

// cmcpRadar draws the contacts on a dish (the terminal radar, contacts by relative bearing on a
// log range scale) and the nearest contact's line under it.
func (c *composer) cmcpRadar(n *ui.Node, r Rect) {
	m := rowMap(n.Props["contacts"])
	keys := contactKeys(m)
	dh := r.H
	info := r.H >= 6
	if info {
		dh--
	}
	cx, cy := r.X+r.W/2, r.Y+dh/2
	rh := max(min(r.W/4, dh/2), 1)
	ring := c.dim()
	for a := 0.0; a < 2*math.Pi; a += math.Pi / 16 {
		c.b.Set(cx+int(math.Round(math.Cos(a)*float64(2*rh))), cy+int(math.Round(math.Sin(a)*float64(rh))), '·', ring)
	}
	dmax := numOr(n.Props["range_m"], 0)
	for _, k := range keys {
		dmax = math.Max(dmax, numOr(asMap(m[k])["distance_m"], 0))
	}
	sel := cstr(n.Props["selected"])
	for _, k := range keys {
		ct := asMap(m[k])
		bear := asMap(ct["rel"])
		if bear == nil {
			bear = asMap(ct["bearing"])
		}
		rf := 0.0
		if d := numOr(ct["distance_m"], 0); dmax > 0 {
			rf = math.Log10(1+d) / math.Log10(1+dmax)
		}
		a := numOr(bear["az"], 0) * math.Pi / 180
		g := '·'
		switch t := cstr(ct["type"]); {
		case t == "Ship":
			g = '▲'
		case t == "Planet" || t == "Star":
			g = '●'
		case t != "":
			g = '◆'
		}
		st := c.iff(cstr(ct["iff"]))
		if k == sel {
			st = c.accentBold()
		}
		c.b.Set(cx+int(math.Round(math.Sin(a)*rf*float64(2*rh))), cy-int(math.Round(math.Cos(a)*rf*float64(rh))), g, st)
	}
	c.b.Set(cx, cy, '✛', c.p.fg("text"))
	if info {
		line := "no contacts"
		if len(keys) > 0 {
			ct := asMap(m[keys[0]])
			bear := ct["rel"]
			if bear == nil {
				bear = ct["bearing"]
			}
			line = fmt.Sprintf("%s %s %s", keys[0], cstr(ct["name"]), cstr(bear))
		}
		c.b.Text(r.X, r.Y+dh, r.W, line, c.p.fg("text"))
	}
}

// cmcpViewscreen is the viewscreen as text: what it shows and the contacts in view.
func (c *composer) cmcpViewscreen(n *ui.Node, r Rect) {
	view := asMap(n.Props["view"])
	mode := cstr(view["mode"])
	if mode == "" {
		mode = cstr(n.Props["mode"])
	}
	if mode == "" {
		mode = "forward"
	}
	c.b.Text(r.X, r.Y, r.W, "VIEWSCREEN  "+strings.ToUpper(mode), c.accentBold())
	m := rowMap(n.Props["contacts"])
	for i, k := range contactKeys(m) {
		if i+1 >= r.H {
			break
		}
		ct := asMap(m[k])
		c.b.Text(r.X+2, r.Y+1+i, r.W-2, fmt.Sprintf("%s  %s", cstr(ct["name"]), cstr(ct["distance_text"])), c.iff(cstr(ct["iff"])))
	}
}

func (c *composer) cmcpSectorMap(n *ui.Node, r Rect) {
	bodies := asMap(asMap(n.Props["map"])["bodies"])
	keys := sortedKeys(bodies)
	pos := func(v ui.Value) (float64, float64) {
		l := asList(v)
		if len(l) < 2 {
			return 0, 0
		}
		return numOr(l[0], 0), numOr(l[1], 0)
	}
	ext := 1.0
	for _, k := range keys {
		x, y := pos(asMap(bodies[k])["pos"])
		ext = math.Max(ext, math.Max(math.Abs(x), math.Abs(y)))
	}
	for _, k := range keys {
		x, y := pos(asMap(bodies[k])["pos"])
		gx := int(float64(r.W) * (1 + x/ext) / 2)
		gy := int(float64(r.H) * (1 - y/ext) / 2)
		c.b.Set(r.X+gx, r.Y+gy, '•', c.p.fg("quaternary"))
		c.b.Text(r.X+gx+1, r.Y+gy, r.W, cstr(asMap(bodies[k])["name"]), c.p.fg("text"))
	}
}

func (c *composer) cmcpPads(n *ui.Node, r Rect) {
	pads := rowMap(n.Props["pads"])
	keys := sortedKeys(pads)
	sel := cstr(n.Props["selected"])
	bh := 4
	prog := numOr(n.Props["progress"], -1)
	hasBar := prog > 0 && r.H > bh+1
	rows := r.H
	if hasBar {
		rows--
	}
	cols := max(1, min(len(keys), r.W/13))
	cw := r.W / cols
	for i, k := range keys {
		pd := asMap(pads[k])
		x, y := r.X+(i%cols)*cw, r.Y+(i/cols)*bh
		if y+bh > r.Y+rows {
			break
		}
		st := c.p.fg("text")
		switch cstr(pd["state"]) {
		case "occupied":
			st = c.p.fg("info")
		case "blocked", "fault":
			st = c.p.fg("alert")
		case "empty":
			st = c.dim()
		}
		if k == sel {
			st = c.accentBold()
		}
		w := min(cw-1, 12)
		if w < 3 {
			continue
		}
		label := cstr(pd["label"])
		if label == "" {
			label = "Pad " + k
		}
		first := ""
		occ := asMap(pd["occupants"])
		if ok := sortedKeys(occ); len(ok) > 0 {
			first = cstr(asMap(occ[ok[0]])["name"])
			if len(ok) > 1 {
				first = fmt.Sprintf("%s +%d", clipN(first, w-6), len(ok)-1)
			}
		}
		c.b.Text(x, y, w, "┌"+strings.Repeat("─", w-2)+"┐", st)
		c.b.Text(x, y+1, w, "│"+fmt.Sprintf("%-*s", w-2, clipN(label, w-2))+"│", st)
		c.b.Text(x, y+2, w, "│"+fmt.Sprintf("%-*s", w-2, clipN(first, w-2))+"│", st)
		c.b.Text(x, y+3, w, "└"+strings.Repeat("─", w-2)+"┘", st)
	}
	if hasBar {
		c.bar(r.X, r.Y+r.H-1, r.W, prog/100, c.p.fg("accent"))
	}
}

// ---- values: props are JSON-like ----

func clipN(s string, n int) string {
	r := []rune(s)
	if len(r) > max(n, 0) {
		r = r[:max(n, 0)]
	}
	return string(r)
}

func cnum(v ui.Value) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func numOr(v ui.Value, d float64) float64 {
	if f, ok := cnum(v); ok {
		return f
	}
	return d
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func fmtNum(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e12 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', 2, 64)
}

// cstr is a value as the native renderer shows it: numbers without a needless fraction, a bearing
// {az, mark} in the game's form (333+22), a named object by its name, lists comma-separated.
func cstr(v ui.Value) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case float64, float32, int, int64, json.Number:
		f, _ := cnum(x)
		return fmtNum(f)
	case map[string]ui.Value:
		if az, ok := cnum(x["az"]); ok {
			mk, _ := cnum(x["mark"])
			return fmt.Sprintf("%03.0f%+.0f", az, mk)
		}
		if x["name"] != nil {
			return cstr(x["name"])
		}
		return ""
	case []ui.Value:
		p := make([]string, len(x))
		for i, e := range x {
			p[i] = cstr(e)
		}
		return strings.Join(p, ",")
	}
	return fmt.Sprint(v)
}

func asMap(v ui.Value) map[string]ui.Value {
	m, _ := v.(map[string]ui.Value)
	return m
}

func asList(v ui.Value) []ui.Value {
	l, _ := v.([]ui.Value)
	return l
}

// rowMap is a row source as a map: a map as is, a list keyed by position ("1", "2", ...).
func rowMap(v ui.Value) map[string]ui.Value {
	if m := asMap(v); m != nil {
		return m
	}
	l := asList(v)
	if l == nil {
		return nil
	}
	m := make(map[string]ui.Value, len(l))
	for i, x := range l {
		m[strconv.Itoa(i+1)] = x
	}
	return m
}

// sortedKeys returns a map's keys, numerically when they all are numbers.
func sortedKeys(m map[string]ui.Value) []string {
	k := make([]string, 0, len(m))
	numeric := true
	for key := range m {
		k = append(k, key)
		if _, err := strconv.ParseFloat(key, 64); err != nil {
			numeric = false
		}
	}
	sort.Slice(k, func(i, j int) bool {
		if numeric {
			a, _ := strconv.ParseFloat(k[i], 64)
			b, _ := strconv.ParseFloat(k[j], 64)
			return a < b
		}
		return k[i] < k[j]
	})
	return k
}

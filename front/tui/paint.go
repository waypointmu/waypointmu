// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// Target is something the keyboard can focus or a hint can activate: a widget in a window.
type Target struct {
	Window string
	Node   ui.NodeID
	Widget string
	Rect   Rect
	Label  string
	Events []string // the events it fires on activation ("click", "change", "submit", ...)
}

// palette is the theme resolved for the current state.
type palette struct {
	lcars bool
	roles map[string]display.RGB
}

func hexRGB(s string) (display.RGB, bool) {
	if len(s) < 7 || s[0] != '#' {
		return display.RGB{}, false
	}
	v, err := strconv.ParseUint(s[1:7], 16, 32)
	if err != nil {
		return display.RGB{}, false
	}
	return display.RGB{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}, true
}

func newPalette(t wm.Theme, state string) palette {
	p := palette{lcars: t.Shapes["elbow"] == "lcars", roles: map[string]display.RGB{}}
	if t.Roles == nil {
		return p
	}
	for r, c := range t.Resolved(state) {
		if rgb, ok := hexRGB(c); ok {
			p.roles[r] = rgb
		}
	}
	return p
}

// fg is a style in a role's colour; the plain theme leaves body text and background to the
// terminal's own colours so it looks native, LCARS paints its black field.
func (p palette) fg(role string) Style {
	if !p.lcars && (role == "text" || role == "") {
		return Style{}
	}
	c, ok := p.roles[role]
	st := Style{FG: c, HasFG: ok}
	return p.withBG(st)
}

func (p palette) withBG(st Style) Style {
	if p.lcars {
		if bg, ok := p.roles["background"]; ok {
			st.BG, st.HasBG = bg, true
		}
	}
	return st
}

// block is a filled LCARS shape: the role colour as background, black text.
func (p palette) block(role string) Style {
	c, ok := p.roles[role]
	bg := p.roles["background"]
	return Style{FG: bg, HasFG: true, BG: c, HasBG: ok}
}

var toneRole = map[string]string{"ok": "info", "warn": "accent", "alert": "alert", "accent": "accent", "dim": "secondary"}

func (p palette) tone(n *ui.Node, def string) Style {
	if t, _ := n.Props["tone"].(string); t != "" {
		st := p.fg(toneRole[t])
		if t == "dim" {
			st.Attr |= Dim
		}
		return st
	}
	return p.fg(def)
}

// composer draws one Scene.
type composer struct {
	b        *Buffer
	p        palette
	targets  []Target
	reader   bool
	noArt    bool // no character art here (Scene.NoArt)
	pointed  bool // Scene.Pointed
	px, py   int
	mapT     *MapTier
	pictures func(name string) ([]byte, error)
}

// Compose draws a Scene into a new buffer and returns it with the focusable targets in drawing
// order (the keyboard order).
func Compose(sc Scene) (*Buffer, []Target) {
	w, h := int(sc.Head.W), int(sc.Head.H)
	c := &composer{b: NewBuffer(w, h), p: newPalette(sc.Theme, sc.State), noArt: sc.NoArt, mapT: sc.Map, pictures: sc.Pictures,
		pointed: sc.Pointed, px: sc.PointerX, py: sc.PointerY}
	if c.p.lcars {
		c.b.Fill(Rect{0, 0, w, h}, ' ', c.p.withBG(Style{}))
	}
	if sc.Frame != nil {
		c.frame(sc.Frame, sc.Arrange)
	}
	for _, v := range sc.Views {
		c.window(sc, v)
	}
	return c.b, c.targets
}

func rect(r wm.Rect) Rect {
	return Rect{X: int(math.Round(r.X)), Y: int(math.Round(r.Y)), W: int(math.Round(r.W)), H: int(math.Round(r.H))}
}

func (c *composer) window(sc Scene, v wm.View) {
	r := rect(v.Box)
	if r.W < 1 || r.H < 1 {
		return
	}
	c.b.stamp(v.Window, "")
	old := c.b.Clip(r)
	defer c.b.Clip(old)
	inner, bordered := innerRect(sc, v, c.p.lcars)
	if bordered && !isLayer(v.Root) {
		focused := sc.Arrange.Focus == v.Window
		heavy := v.Surface == wm.Overlay || v.Surface == wm.Fullscreen
		st := c.p.fg("secondary")
		if focused {
			st = c.p.fg("accent")
			st.Attr |= Bold
		}
		c.border(r, v.Title, heavy || focused, st)
	}
	if inner.W < 1 || inner.H < 1 {
		return
	}
	c.b.Clip(inner)
	if isLayer(v.Root) {
		c.layerInset(v.Root, inner)
	} else {
		c.b.Fill(inner, ' ', c.p.fg("text"))
	}
	res, err := solveWindow(v, inner)
	if err != nil {
		c.b.Text(inner.X, inner.Y, inner.W, "["+err.Error()+"]", c.p.fg("alert"))
		return
	}
	c.node(v.Window, v.Root, res, inner)
}

// border draws a box; heavy uses the heavy line set.
func (c *composer) border(r Rect, title string, heavy bool, st Style) {
	h, vv, tl, tr, bl, br := '─', '│', '╭', '╮', '╰', '╯'
	if heavy {
		h, vv, tl, tr, bl, br = '━', '┃', '┏', '┓', '┗', '┛'
	}
	x1, y1 := r.X+r.W-1, r.Y+r.H-1
	for x := r.X + 1; x < x1; x++ {
		c.b.Set(x, r.Y, h, st)
		c.b.Set(x, y1, h, st)
	}
	for y := r.Y + 1; y < y1; y++ {
		c.b.Set(r.X, y, vv, st)
		c.b.Set(x1, y, vv, st)
	}
	c.b.Set(r.X, r.Y, tl, st)
	c.b.Set(x1, r.Y, tr, st)
	c.b.Set(r.X, y1, bl, st)
	c.b.Set(x1, y1, br, st)
	if title != "" && r.W > 4 {
		c.b.Text(r.X+2, r.Y, r.W-4, " "+title+" ", st)
	}
}

// frame draws the screen chrome: LCARS elbows, bands, nav column and the LOG pill, or a plain box.
func (c *composer) frame(f *ui.Node, a wm.Arrangement) {
	c.b.stamp("", f.ID)
	fr, ct := rect(a.Frame), rect(a.Content)
	if !c.p.lcars {
		c.border(fr, "", false, c.p.fg("secondary"))
		return
	}
	vars, _ := f.Props["vars"].(map[string]ui.Value)
	left := ct.X - fr.X
	y0, y1 := fr.Y, fr.Y+fr.H-1
	top := strings.Join(listText(f.Props["top"]), " ▀▀ ")
	bottom := strings.Join(listText(f.Props["bottom"]), "   ")
	band := c.p.fg("primary")
	for x := fr.X + left; x < fr.X+fr.W; x++ {
		c.b.Set(x, y0, '▀', band)
		c.b.Set(x, y1, '▄', band)
	}
	text := c.p.fg("secondary")
	text.Attr |= Bold
	if top != "" {
		c.b.Text(fr.X+left+2, y0, fr.W-left-3, " "+fill(top, vars)+" ", text)
	}
	if bottom != "" {
		c.b.Text(fr.X+left+2, y1, fr.W-left-3, " "+fill(bottom, vars)+" ", text)
	}
	if f.Props["log"] == true {
		pill := " LOG - EXPAND "
		if f.Props["expanded"] == true {
			pill = " LOG - SHRINK "
		}
		x := fr.X + fr.W - TextWidth(pill) - 2
		c.b.Set(x-1, y1, '▐', c.p.fg("tertiary"))
		c.b.Text(x, y1, TextWidth(pill), pill, c.p.block("tertiary"))
		c.b.Set(x+TextWidth(pill), y1, '▌', c.p.fg("tertiary"))
		c.targets = append(c.targets, Target{Node: f.ID, Widget: "frame", Rect: Rect{x, y1, TextWidth(pill), 1}, Label: "LOG", Events: []string{"click"}})
	}
	if left <= 0 {
		return
	}
	// the elbow column: a filled block in the primary colour, curved at both ends
	elbow := c.p.fg("primary")
	for y := y0; y <= y1; y++ {
		for x := fr.X; x < fr.X+left-1; x++ {
			ch := '█'
			switch {
			case y == y0 && x == fr.X:
				ch = '▟'
			case y == y1 && x == fr.X:
				ch = '▜'
			}
			c.b.Set(x, y, ch, elbow)
		}
	}
	cur, _ := f.Props["current"].(string)
	row := y0 + 2
	navs, _ := f.Props["nav"].([]ui.Value)
	for i, nv := range navs {
		m, _ := nv.(map[string]ui.Value)
		label := ui.Format(m["label"])
		role := []string{"secondary", "tertiary", "quaternary", "accent"}[i%4]
		st := c.p.block(role)
		if cur != "" && ui.Format(m["show"]) == cur {
			st = c.p.block("accent")
			st.Attr |= Bold
		}
		w := left - 3
		cell := " " + label + strings.Repeat(" ", max(w-1-TextWidth(label), 0))
		c.b.Text(fr.X+1, row, w, cell, st)
		c.targets = append(c.targets, Target{Node: f.ID, Widget: "frame.nav", Rect: Rect{fr.X + 1, row, w, 1}, Label: label, Events: []string{"select"}})
		row += 2
		if row >= y1 {
			break
		}
	}
}

func fill(s string, vars map[string]ui.Value) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{"+k+"}", ui.Format(v))
	}
	return s
}

func str(n *ui.Node, keys ...string) string {
	for _, k := range keys {
		if v, ok := n.Props[k]; ok && v != nil {
			return ui.Format(v)
		}
	}
	return ""
}

func num(v ui.Value) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

func listText(v ui.Value) []string {
	l, _ := v.([]ui.Value)
	out := make([]string, 0, len(l))
	for _, it := range l {
		switch x := it.(type) {
		case map[string]ui.Value:
			s := ""
			for _, k := range []string{"label", "text", "name", "title", "value"} {
				if v, ok := x[k]; ok {
					s = ui.Format(v)
					break
				}
			}
			out = append(out, s)
		default:
			out = append(out, ui.Format(x))
		}
	}
	return out
}

var focusable = map[string][]string{
	"button": {"click"}, "toggle": {"change"}, "select": {"change"}, "slider": {"change"}, "input": {"submit"},
	"cmdline": {"submit"}, "link": {"click"}, "menu": {"pick"}, "editor": {"change"}, "tree": {"select"},
	"radar": {"pick"}, "map": {"select"}, "menubar": {"command"}, "tabs": {"select"},
}

func (c *composer) addTarget(win string, n *ui.Node, r Rect, label string) {
	evs := focusable[n.Widget]
	switch n.Widget {
	case "list", "table", "bar-list":
		if n.Props["selectable"] != true && len(n.On) == 0 {
			return
		}
		evs = []string{"select"}
	case "label":
		if n.Props["click"] != true && len(n.On) == 0 {
			return
		}
		evs = []string{"click"}
	}
	if evs == nil {
		if _, ok := n.On["click"]; !ok {
			return
		}
		evs = []string{"click"}
	}
	if n.Props["enabled"] == false {
		return
	}
	c.targets = append(c.targets, Target{Window: win, Node: n.ID, Widget: n.Widget, Rect: r, Label: label, Events: evs})
}

// node paints n and its children in the boxes the solver gave them.
func (c *composer) node(win string, n *ui.Node, res ui.LayoutResult, origin Rect) {
	b, ok := res[n.ID]
	if !ok {
		return
	}
	r := Rect{origin.X + b.Col, origin.Y + b.Row, b.Cols, b.Rows}
	if r.W <= 0 || r.H <= 0 {
		return
	}
	c.b.stamp(win, n.ID)
	old := c.b.Clip(r.intersect(c.b.clip))
	label := c.paint(win, n, r)
	c.addTarget(win, n, r, label)
	kids := n.Children
	if n.Widget == "tabs" && len(kids) > 0 {
		sel := 0
		if s, ok := num(n.Props["selected"]); ok {
			sel = int(s)
		} else if id, ok := n.Props["selected"].(string); ok {
			for i, k := range kids {
				if string(k.ID) == id {
					sel = i
				}
			}
		}
		kids = kids[min(max(sel, 0), len(kids)-1):][:1]
	}
	if g, ok := c.art(n, r); ok {
		c.anchored(win, n, g, r) // the drawing stands in for its fallback widgets
		kids = nil
	}
	for _, k := range kids {
		c.node(win, k, res, origin)
	}
	c.b.Clip(old)
}

// paint draws one widget and returns a short label for focus lists and hints.
func (c *composer) paint(win string, n *ui.Node, r Rect) string {
	p, b := c.p, c.b
	text := p.tone(n, "text")
	put := func(row int, s string, st Style) {
		if row < r.H {
			b.Text(r.X, r.Y+row, r.W, s, st)
		}
	}
	if label, ok := c.part(n, r); ok {
		return label
	}
	switch n.Widget {
	case "box", "dialog":
		title := str(n, "title")
		border, _ := n.Props["border"].(string)
		if n.Widget == "dialog" || title != "" || (border != "" && border != "none") {
			c.border(r, title, n.Widget == "dialog" || border == "heavy" || border == "double", p.fg("secondary"))
		}
		if n.Widget == "dialog" {
			btns := listText(n.Props["buttons"])
			x := r.X + r.W - 2
			for i := len(btns) - 1; i >= 0; i-- {
				if !c.noArt {
					x -= TextWidth(btns[i]) + 5
					c.pill(x, r.Y+r.H-1, TextWidth(btns[i])+4, btns[i], pillIdle)
					continue
				}
				s := "[ " + btns[i] + " ]"
				x -= TextWidth(s) + 1
				b.Text(x, r.Y+r.H-1, TextWidth(s), s, p.fg("accent"))
			}
		}
		return title
	case "tabs":
		x := r.X
		sel := 0
		if s, ok := num(n.Props["selected"]); ok {
			sel = int(s)
		}
		for i, k := range n.Children {
			l := str(k, "label", "title")
			if l == "" {
				l = string(k.ID)
			}
			st := p.fg("secondary")
			if i == sel {
				st = p.block("accent")
			}
			x += b.Text(x, r.Y, r.W-(x-r.X), " "+l+" ", st) + 1
		}
		return "tabs"
	case "separator":
		for x := r.X; x < r.X+r.W; x++ {
			b.Set(x, r.Y, '─', p.fg("secondary"))
		}
	case "text", "heading", "code", "badge", "rich", "notice":
		s := str(n, "value", "text", "template")
		st := text
		switch n.Widget {
		case "heading":
			st = p.tone(n, "primary")
			st.Attr |= Bold
		case "badge":
			st = p.block("accent")
			s = " " + s + " "
		case "notice":
			st = p.tone(n, "info")
		}
		align, _ := n.Props["align"].(string)
		for i, line := range wrap(s, r.W, n.Props["wrap"] != false) {
			x := r.X
			switch align {
			case "center":
				x += max((r.W-TextWidth(line))/2, 0)
			case "right":
				x += max(r.W-TextWidth(line), 0)
			}
			if i < r.H {
				b.Text(x, r.Y+i, r.W, line, st)
			}
		}
		return s
	case "label":
		if s, ok := c.mudletLabel(n, r); ok {
			return s
		}
		s := str(n, "text", "label")
		align, _ := n.Props["align"].(string)
		x := r.X
		switch align {
		case "center":
			x += max((r.W-TextWidth(s))/2, 0)
		case "right":
			x += max(r.W-TextWidth(s), 0)
		}
		b.Text(x, r.Y, r.W, s, text)
		return s
	case "link":
		s := str(n, "text", "href", "cmd")
		st := p.fg("info")
		st.Attr |= Underline
		put(0, s, st)
		return s
	case "console", "textport", "log":
		if n.Widget == "console" && c.mudletConsole(n, r) {
			return n.Widget
		}
		lines := listText(n.Props["lines"])
		if n.Widget == "log" {
			lines = listText(n.Props["rows"])
		}
		if len(lines) == 0 && n.Widget != "log" {
			lines = []string{"(game text)"}
		}
		var rows []string
		for _, l := range lines {
			rows = append(rows, wrap(l, r.W, true)...)
		}
		start := max(len(rows)-r.H, 0)
		for i, l := range rows[start:] {
			put(i, l, p.fg("text"))
		}
		return n.Widget
	case "gauge", "meter":
		return c.gauge(n, r)
	case "spark", "graph":
		vals := numbers(n.Props["value"])
		lo, hi := minmax(vals)
		if v, ok := num(n.Props["min"]); ok {
			lo = v
		}
		if v, ok := num(n.Props["max"]); ok {
			hi = v
		}
		ticks := []rune("▁▂▃▄▅▆▇█")
		start := max(len(vals)-r.W, 0)
		for i, v := range vals[start:] {
			f := 0.0
			if hi > lo {
				f = (v - lo) / (hi - lo)
			}
			b.Set(r.X+i, r.Y+r.H-1, ticks[int(math.Round(math.Max(0, math.Min(1, f))*7))], p.fg("primary"))
		}
	case "list", "bar-list", "table":
		rows, _ := n.Props["rows"].([]ui.Value)
		cols := listText(n.Props["columns"])
		keys := columnKeys(n.Props["columns"], cols)
		y := 0
		if n.Widget == "table" && len(cols) > 0 {
			h := p.fg("primary")
			h.Attr |= Bold
			put(y, strings.Join(cols, "  "), h)
			y++
		}
		for _, row := range rows {
			put(y, rowText(row, keys), text)
			y++
		}
		return n.Widget
	case "tree":
		for i, s := range listText(n.Props["nodes"]) {
			put(i, "▸ "+s, text)
		}
		return "tree"
	case "kv":
		y := 0
		switch rows := n.Props["rows"].(type) {
		case map[string]ui.Value:
			keys := make([]string, 0, len(rows))
			for k := range rows {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				b.Text(r.X, r.Y+y, r.W, k+": ", p.fg("secondary"))
				b.Text(r.X+TextWidth(k)+2, r.Y+y, r.W-TextWidth(k)-2, ui.Format(rows[k]), text)
				y++
			}
		case []ui.Value:
			for _, it := range rows {
				put(y, rowText(it, nil), text)
				y++
			}
		}
	case "button":
		s := str(n, "text", "label")
		if p.lcars {
			st := p.block("tertiary")
			if t, _ := n.Props["tone"].(string); t != "" {
				st = p.block(toneRole[t])
			}
			b.Set(r.X, r.Y, '▐', p.fg(roleOfBlock(st, p)))
			b.Text(r.X+1, r.Y, r.W-2, " "+s+" ", st)
			b.Set(r.X+1+min(TextWidth(s)+2, r.W-2), r.Y, '▌', p.fg(roleOfBlock(st, p)))
		} else if !c.noArt {
			tone := pillIdle
			switch t, _ := n.Props["tone"].(string); {
			case n.Props["enabled"] == false:
				tone = pillOff
			case n.Props["state"] == "down":
				tone = pillOn
			case t == "alert":
				tone = pillDanger
			}
			if r.H > 0 {
				c.pill(r.X, r.Y, r.W, s, tone)
			}
		} else {
			st := p.tone(n, "accent")
			if t, _ := n.Props["tone"].(string); t != "" && t != "dim" {
				st.Attr |= Reverse // a toned button is filled
			}
			if n.Props["state"] == "down" {
				st.Attr |= Reverse | Bold // pressed: the selected one of a row of tabs
			}
			put(0, "[ "+s+" ]", st)
		}
		return s
	case "toggle":
		mark := "[ ]"
		if v, _ := n.Props["value"].(bool); v {
			mark = "[x]"
		}
		if !c.noArt {
			mark = map[string]string{"[ ]": "☐", "[x]": "☑"}[mark]
		}
		s := str(n, "text")
		put(0, mark+" "+s, text)
		return s
	case "select":
		s := str(n, "value")
		put(0, s+" ▾", text)
		return s
	case "slider":
		v, _ := num(n.Props["value"])
		lo, _ := num(n.Props["min"])
		hi, ok := num(n.Props["max"])
		if !ok {
			hi = 100
		}
		f := 0.0
		if hi > lo {
			f = (v - lo) / (hi - lo)
		}
		pos := int(math.Round(math.Max(0, math.Min(1, f)) * float64(max(r.W-1, 0))))
		for x := range r.W {
			ch := '─'
			if x == pos {
				ch = '●'
			}
			b.Set(r.X+x, r.Y, ch, p.fg("primary"))
		}
		return ui.Format(v)
	case "input":
		v := str(n, "value")
		st := text
		if n.Props["secret"] == true {
			v = strings.Repeat("•", len([]rune(v)))
		}
		if v == "" {
			v, st = str(n, "placeholder"), p.fg("secondary")
			st.Attr |= Dim
		}
		put(0, "› "+v, st)
		return str(n, "placeholder")
	case "cmdline":
		put(0, str(n, "prompt")+"› ", p.fg("accent"))
		return "command line"
	case "menu":
		for i, s := range listText(n.Props["items"]) {
			put(i, " "+s, text)
		}
		return "menu"
	case "menubar":
		x := r.X
		for _, m := range listText(n.Props["menus"]) {
			x += c.accel(x, r.Y, r.X+r.W-x, " "+m+" ")
		}
		return "menu bar"
	case "statusbar":
		put(0, " "+strings.Join(listText(n.Props["segments"]), " │ "), p.block("secondary"))
	case "editor":
		lines := strings.Split(str(n, "value"), "\n")
		gw := len(strconv.Itoa(len(lines))) + 1
		for i, l := range lines {
			if i >= r.H {
				break
			}
			b.Text(r.X, r.Y+i, gw, strconv.Itoa(i+1), p.fg("secondary"))
			b.Text(r.X+gw+1, r.Y+i, r.W-gw-1, l, text)
		}
		return "editor"
	case "diff":
		for i, l := range diffLines(str(n, "left"), str(n, "right")) {
			st := text
			switch {
			case strings.HasPrefix(l, "+"):
				st = p.fg("info")
			case strings.HasPrefix(l, "-"):
				st = p.fg("alert")
			}
			put(i, l, st)
		}
	case "radar":
		c.radar(n, r)
		return "radar"
	case "elbow":
		st := p.fg(colorRole(n, "primary"))
		corner, _ := n.Props["corner"].(string)
		ch := map[string]rune{"tl": '▛', "tr": '▜', "bl": '▙', "br": '▟'}[corner]
		if ch == 0 {
			ch = '▛'
		}
		b.Set(r.X, r.Y, ch, st)
		for x := r.X + 1; x < r.X+r.W; x++ {
			b.Set(x, r.Y, '▀', st)
		}
		if t := str(n, "text"); t != "" {
			b.Text(r.X+2, r.Y, r.W-3, " "+t+" ", p.block(colorRole(n, "primary")))
		}
	case "band":
		role := colorRole(n, "primary")
		ch := '▀'
		if e, _ := n.Props["edge"].(string); e == "bottom" {
			ch = '▄'
		}
		for x := r.X; x < r.X+r.W; x++ {
			b.Set(x, r.Y, ch, p.fg(role))
		}
		segs := listText(n.Props["segments"])
		if t := str(n, "text"); t != "" {
			segs = append([]string{t}, segs...)
		}
		x := r.X + 2
		for _, s := range segs {
			x += b.Text(x, r.Y, r.X+r.W-x, " "+s+" ", p.block(role)) + 2
		}
	case "image", "sprite", "scene", "canvas", "mud3d":
		if n.Widget == "mud3d" && !c.noArt && c.pictures != nil {
			if name := str(n, "picture"); name != "" {
				if pic, err := c.pictures(pictureName(name, r)); err == nil && c.drawModelCells(pic, r) {
					return str(n, "alt")
				}
			}
		}
		if g, ok := c.art(n, r); ok {
			c.drawCellArt(g, r)
			return str(n, "alt")
		}
		if n.Widget == "canvas" && len(n.Children) > 0 {
			return str(n, "alt") // the fallback widgets are drawn
		}
		st := p.fg("secondary")
		st.Attr |= Dim
		put(0, "["+str(n, "alt")+"]", st)
		return str(n, "alt")
	case "mapview":
		s := str(n, "alt")
		if c.paintMap(n, r) {
			return s
		}
		if s == "" {
			s = "map: shown in a graphical client"
		}
		put(0, "["+s+"]", p.fg("secondary"))
		return s
	case "map":
		s := "[map]"
		if here := str(n, "here"); here != "" {
			s = "[map: " + here + "]"
		}
		put(0, s, p.fg("secondary"))
		return "map"
	}
	return ""
}

// accel writes a menu label, underlining the letter after '&', and returns the cells used.
func (c *composer) accel(x, y, maxW int, s string) int {
	st := c.p.fg("text")
	used := 0
	under := false
	for _, r := range s {
		if r == '&' && !under {
			under = true
			continue
		}
		cs := st
		if under {
			cs.Attr |= Underline
			under = false
		}
		if used+RuneWidth(r) > maxW {
			break
		}
		used += c.b.Set(x+used, y, r, cs)
	}
	return used
}

func colorRole(n *ui.Node, def string) string {
	if s, _ := n.Props["color"].(string); s != "" && !strings.HasPrefix(s, "#") {
		return s
	}
	return def
}

func roleOfBlock(st Style, p palette) string {
	for r, c := range p.roles {
		if c == st.BG && r != "background" && r != "text" {
			return r
		}
	}
	return "tertiary"
}

func (c *composer) gauge(n *ui.Node, r Rect) string {
	p := c.p
	val, _ := num(n.Props["value"])
	mx, ok := num(n.Props["max"])
	if !ok || mx == 0 {
		mx = 100
	}
	frac := math.Max(0, math.Min(1, val/mx))
	raw := str(n, "label", "text")
	label := wm.GaugeText(raw, n.Props)
	pct := ui.Format(math.Round(frac*100)) + "%"
	switch {
	case strings.Contains(raw, "{pct}"):
		pct = "" // the text already says it
	case ok && !strings.ContainsAny(label, "0123456789"):
		pct = ui.Format(val) + "/" + ui.Format(mx) // no numbers in the text: the value itself, as a GMCP+ bar
	}
	role := "primary"
	switch {
	case frac < 0.25:
		role = "alert"
	case frac < 0.5:
		role = "accent"
	}
	if t, _ := n.Props["tone"].(string); t != "" {
		role = toneRole[t]
	}
	x := r.X
	if label != "" {
		x += c.b.Text(x, r.Y, r.W, label+" ", p.fg("secondary"))
	}
	barW := r.X + r.W - x - TextWidth(pct) - 1
	if pct == "" {
		barW++
	}
	if barW < 1 {
		c.b.Text(x, r.Y, r.X+r.W-x, pct, p.fg(role))
		return label
	}
	eighths := int(math.Round(frac * float64(barW) * 8))
	for i := range barW {
		ch, st := '░', p.fg(role)
		st.Attr |= Dim // the track
		if eighths > i*8 {
			st.Attr &^= Dim
		}
		switch {
		case eighths >= (i+1)*8:
			ch = '█'
		case eighths > i*8:
			ch = []rune("▏▎▍▌▋▊▉")[eighths-i*8-1]
		}
		c.b.Set(x+i, r.Y, ch, st)
	}
	c.b.Text(x+barW+1, r.Y, TextWidth(pct), pct, p.fg(role))
	return label + " " + pct
}

// radar draws a dish: rings of dots, the ship at the centre and contacts by bearing and range.
func (c *composer) radar(n *ui.Node, r Rect) {
	p, b := c.p, c.b
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	rh := max(min(r.W/4, r.H/2-1), 1)
	ring := p.fg("secondary")
	for a := 0.0; a < 2*math.Pi; a += math.Pi / 16 {
		b.Set(cx+int(math.Round(math.Cos(a)*float64(2*rh))), cy+int(math.Round(math.Sin(a)*float64(rh))), '·', ring)
	}
	b.Set(cx, cy, '◉', p.fg("accent"))
	rng, ok := num(n.Props["range"])
	if !ok || rng <= 0 {
		rng = 100
	}
	cs, _ := n.Props["contacts"].([]ui.Value)
	for _, cv := range cs {
		m, _ := cv.(map[string]ui.Value)
		brg, ok1 := num(m["bearing"])
		dist, ok2 := num(m["range"])
		if !ok1 || !ok2 {
			continue
		}
		f := math.Min(dist/rng, 1)
		a := (brg - 90) * math.Pi / 180
		b.Set(cx+int(math.Round(math.Cos(a)*f*float64(2*rh))), cy+int(math.Round(math.Sin(a)*f*float64(rh))), '◆', p.fg("alert"))
	}
	if len(cs) > 0 {
		b.Text(r.X, r.Y+r.H-1, r.W, ui.Format(float64(len(cs)))+" contacts", p.fg("secondary"))
	}
}

// columnKeys are the row fields the columns show: a column {key, title} reads key, any other the
// text it is headed with.
func columnKeys(v ui.Value, titles []string) []string {
	l, _ := v.([]ui.Value)
	out := append([]string(nil), titles...)
	for i, it := range l {
		if m, ok := it.(map[string]ui.Value); ok && i < len(out) {
			if k, ok := m["key"].(string); ok && k != "" {
				out[i] = k
			}
		}
	}
	return out
}

func rowText(row ui.Value, cols []string) string {
	switch x := row.(type) {
	case map[string]ui.Value:
		if len(cols) > 0 {
			parts := make([]string, len(cols))
			for i, c := range cols {
				parts[i] = ui.Format(x[c])
			}
			return strings.Join(parts, "  ")
		}
		for _, k := range []string{"label", "text", "name", "title"} {
			if v, ok := x[k]; ok {
				return ui.Format(v)
			}
		}
		return ui.Format(x)
	case []ui.Value:
		parts := make([]string, len(x))
		for i, v := range x {
			parts[i] = ui.Format(v)
		}
		return strings.Join(parts, "  ")
	}
	return ui.Format(row)
}

func numbers(v ui.Value) []float64 {
	l, _ := v.([]ui.Value)
	out := make([]float64, 0, len(l))
	for _, x := range l {
		if f, ok := num(x); ok {
			out = append(out, f)
		}
	}
	return out
}

func minmax(v []float64) (float64, float64) {
	if len(v) == 0 {
		return 0, 1
	}
	return slices.Min(v), slices.Max(v)
}

// wrap splits s into lines of at most w cells (on spaces where possible); without wrapping it
// only splits on newlines.
func wrap(s string, w int, on bool) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if !on || w <= 0 || TextWidth(para) <= w {
			out = append(out, para)
			continue
		}
		line, lw := "", 0
		for _, word := range strings.Fields(para) {
			ww := TextWidth(word)
			switch {
			case lw == 0:
				line, lw = word, ww
			case lw+1+ww <= w:
				line, lw = line+" "+word, lw+1+ww
			default:
				out = append(out, line)
				line, lw = word, ww
			}
			for lw > w {
				out = append(out, string([]rune(line)[:w]))
				line = string([]rune(line)[w:])
				lw = TextWidth(line)
			}
		}
		out = append(out, line)
	}
	return out
}

// diffLines is a unified line diff of two texts (common prefix and suffix kept, the middle shown as
// removals then additions): enough for the object editor's before/after view.
func diffLines(a, b string) []string {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	i := 0
	for i < len(la) && i < len(lb) && la[i] == lb[i] {
		i++
	}
	j := 0
	for j < len(la)-i && j < len(lb)-i && la[len(la)-1-j] == lb[len(lb)-1-j] {
		j++
	}
	var out []string
	for _, l := range la[:i] {
		out = append(out, " "+l)
	}
	for _, l := range la[i : len(la)-j] {
		out = append(out, "-"+l)
	}
	for _, l := range lb[i : len(lb)-j] {
		out = append(out, "+"+l)
	}
	for _, l := range la[len(la)-j:] {
		out = append(out, " "+l)
	}
	return out
}

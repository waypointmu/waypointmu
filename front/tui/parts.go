// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"math"
	"strings"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

// How the parts of a declared widget (a cairn layout) look in character cells. A layout names
// style roles ("card danger", "health low", "badge", "members"); this file and ui/layout_parts.go
// are all a terminal knows about them. Colours are the theme's roles.

// meterLook is a gauge role's colour role and the mark before its label.
var meterLook = map[string]struct {
	role string
	icon rune
}{
	"health": {"alert", '♥'},
	"mana":   {"info", '◆'},
	"moves":  {"quaternary", '»'},
	"xp":     {"primary", '★'},
	"foe":    {"alert", 0},
}

func (p palette) colour(role string) Style {
	col, ok := p.roles[role]
	return p.withBG(Style{FG: col, HasFG: ok})
}

func blendRGB(a, b display.RGB, f float64) display.RGB {
	m := func(x, y uint8) uint8 { return uint8(math.Round(float64(x)*f + float64(y)*(1-f))) }
	return display.RGB{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B)}
}

// part paints n when it is a part with a role this file knows; ok is false for everything else.
func (c *composer) part(n *ui.Node, r Rect) (string, bool) {
	if s, _ := n.Props["role"].(string); s == "" {
		return "", false
	}
	p, b := c.p, c.b
	label, _ := n.Props["label"].(string)
	switch n.Widget {
	case "stack", "col", "row", "box":
		switch {
		case ui.HasRole(n, "card") && label != "":
			role := "secondary"
			if ui.HasRole(n, "danger") {
				role = "alert"
			}
			st := p.colour(role)
			c.border(r, "", false, st)
			st.Attr |= Bold
			b.Text(r.X+2, r.Y, r.W-4, " "+label+" ", st)
			return label, true
		case ui.HasRole(n, "section") && label != "":
			st := p.colour("secondary")
			head := strings.ToUpper(label)
			st.Attr |= Bold
			x := r.X + b.Text(r.X, r.Y, r.W, head+" ", st)
			st.Attr = Dim
			for ; x < r.X+r.W; x++ {
				b.Set(x, r.Y, '─', st)
			}
			return label, true
		}
	case "label":
		s := str(n, "text", "label")
		if s == "" {
			return "", true
		}
		var st Style
		switch {
		case ui.HasRole(n, "badge"):
			st = p.block("primary")
			if !st.HasBG {
				st = Style{Attr: Reverse}
			}
			st.Attr |= Bold
			b.Text(r.X+max(r.W-TextWidth(s)-2, 0), r.Y, r.W, " "+s+" ", st)
			return s, true
		case ui.HasRole(n, "title"):
			st = p.colour("primary")
			st.Attr |= Bold
		case ui.HasRole(n, "strong"):
			st = p.fg("text")
			st.Attr |= Bold
		case ui.HasRole(n, "dim"):
			st = p.colour("secondary")
			if !st.HasFG {
				st.Attr |= Dim
			}
		default:
			return "", false
		}
		b.Text(r.X, r.Y, r.W, clipText(s, r.W), st)
		return s, true
	case "mapview":
		if ui.HasRole(n, "map") && c.paintMap(centredMap(n, r), r) {
			return str(n, "alt"), true
		}
	case "button":
		switch {
		case ui.HasRole(n, "tab"):
			return c.tab(n, r), true
		case ui.HasRole(n, "quiet"):
			s := str(n, "text")
			st := p.colour("secondary")
			if !st.HasFG {
				st.Attr |= Underline
			}
			b.Text(r.X, r.Y, r.W, " "+clipText(s, r.W-2)+" ", st)
			return s, true
		}
	case "input":
		if ui.HasRole(n, "say") {
			c.say(n, r)
			return str(n, "placeholder"), true
		}
	case "log":
		if ui.HasRole(n, "messages") {
			c.messages(n, r)
			return "messages", true
		}
	case "gauge", "meter":
		for word, look := range meterLook {
			if ui.HasRole(n, word) {
				return c.meter(n, r, look.role, look.icon), true
			}
		}
	case "list":
		if ui.HasRole(n, "members") {
			c.members(n, r)
			return "members", true
		}
	}
	return "", false
}

func clipText(s string, w int) string {
	if TextWidth(s) <= w || w < 1 {
		return s
	}
	out := []rune(s)
	for len(out) > 0 && TextWidth(string(out)) > w-1 {
		out = out[:len(out)-1]
	}
	return string(out) + "…"
}

// meterText is "value/max" in at most w cells: whole numbers where they fit, then thousands.
func meterText(val, mx float64, w int) string {
	if mx <= 0 {
		return ui.Format(math.Round(val))
	}
	s := ui.Format(math.Round(val)) + "/" + ui.Format(math.Round(mx))
	if len(s) <= w {
		return s
	}
	k := func(v float64) string {
		switch {
		case v >= 1e6:
			return ui.Format(math.Round(v/1e5)/10) + "M"
		case v >= 1e4:
			return ui.Format(math.Round(v/1e3)) + "k"
		case v >= 1e3:
			return ui.Format(math.Round(v/100)/10) + "k"
		}
		return ui.Format(math.Round(v))
	}
	return k(val) + "/" + k(mx)
}

// bar draws a gauge's track and fill in w cells from x, in eighths of a cell.
func (c *composer) bar(x, y, w int, frac float64, role string, muted bool) {
	fillSt := c.p.colour(role)
	track := fillSt
	bg, hasBG := c.p.roles["background"]
	if !hasBG {
		bg = display.RGB{R: 40, G: 40, B: 48}
	}
	if fillSt.HasFG {
		if muted {
			fillSt.FG = blendRGB(fillSt.FG, bg, 0.6)
		}
		track.FG = blendRGB(fillSt.FG, bg, 0.38)
	} else {
		track.Attr |= Dim
	}
	eighths := int(math.Round(math.Max(0, math.Min(1, frac)) * float64(w) * 8))
	if frac > 0 && eighths == 0 {
		eighths = 1
	}
	for i := range w {
		switch {
		case eighths >= (i+1)*8:
			c.b.Set(x+i, y, '█', fillSt)
		case eighths > i*8:
			edge := fillSt
			if fillSt.HasFG {
				edge.BG, edge.HasBG = blendRGB(fillSt.FG, bg, 0.14), true // the track shows in the rest of the cell
			}
			c.b.Set(x+i, y, []rune("▏▎▍▌▋▊▉")[eighths-i*8-1], edge)
		default:
			c.b.Set(x+i, y, '░', track)
		}
	}
}

const meterValueW = 7

// meter is a gauge with a role: mark, label, bar and value in fixed columns, so the bars of
// neighbouring meters line up.
func (c *composer) meter(n *ui.Node, r Rect, role string, icon rune) string {
	p, b := c.p, c.b
	val, _ := num(n.Props["value"])
	mx, _ := num(n.Props["max"])
	name := str(n, "text", "label")
	if v, ok := n.Props["text"].(string); ok {
		name = v
	}
	x := r.X
	if icon != 0 && r.W >= 24 {
		b.Set(x, r.Y, icon, p.colour(role))
		x += 2
	}
	if name != "" {
		st := p.colour("secondary")
		lw := 5
		if r.W < 28 {
			lw = 2
		}
		b.Text(x, r.Y, lw, name, st)
		x += max(lw, min(TextWidth(name), lw)) + 1
	}
	value := meterText(val, mx, meterValueW)
	vw := max(meterValueW, TextWidth(value))
	if ui.HasRole(n, "percent") {
		f := 0.0
		if mx > 0 {
			f = val / mx * 100
		}
		value = ui.Format(math.Round(f)) + "%"
		vw = 4
	}
	vs := p.fg("text")
	vs.Attr |= Bold
	if ui.HasRole(n, "low") || ui.HasRole(n, "foe") {
		vs = p.colour("alert")
		vs.Attr |= Bold
	}
	bw := r.X + r.W - x - vw - 1
	if mx > 0 && bw >= 3 {
		c.bar(x, r.Y, bw, val/mx, role, false)
	}
	b.Text(r.X+r.W-TextWidth(value), r.Y, TextWidth(value), value, vs)
	return name + " " + value
}

// members is a list of people: a name and what is known of them, over their health bar.
func (c *composer) members(n *ui.Node, r Rect) {
	p, b := c.p, c.b
	rows, _ := n.Props["rows"].([]ui.Value)
	y := r.Y
	for _, row := range rows {
		m, _ := row.(map[string]ui.Value)
		away, _ := m["away"].(bool)
		name, detail := ui.Format(m["name"]), ""
		if d, ok := m["detail"].(string); ok {
			detail = strings.ReplaceAll(d, "  ·  ", " · ")
		}
		ns := p.fg("text")
		ns.Attr |= Bold
		if away {
			ns = p.colour("secondary")
		}
		used := b.Text(r.X, y, r.W, clipText(name, r.W), ns)
		if room := r.W - used - 2; detail != "" && room > 4 {
			d := clipText(detail, room)
			b.Text(r.X+r.W-TextWidth(d), y, TextWidth(d), d, p.colour("secondary"))
		}
		val, _ := num(m["value"])
		mx, _ := num(m["max"])
		if mx > 0 {
			value := meterText(val, mx, meterValueW)
			vw := max(meterValueW, TextWidth(value))
			c.bar(r.X+2, y+1, r.W-2-vw-1, val/mx, "alert", away)
			vs := p.colour("secondary")
			b.Text(r.X+r.W-TextWidth(value), y+1, TextWidth(value), value, vs)
		}
		y += ui.MemberRows(row)
	}
}

// hues are the theme roles a part's numbered hues are drawn in: a channel, a speaker.
var hues = []string{"primary", "quaternary", "info", "accent", "alert", "tertiary"}

func hueRole(v ui.Value) string {
	f, _ := num(v)
	return hues[int(math.Abs(f))%len(hues)]
}

// tab is one pill of a row with the role "tabs": filled when it is the one shown.
func (c *composer) tab(n *ui.Node, r Rect) string {
	s := str(n, "text")
	st := c.p.colour("secondary")
	switch {
	case ui.HasRole(n, "on"):
		st = c.p.block("primary")
		if !st.HasBG {
			st = Style{Attr: Reverse}
		}
		st.Attr |= Bold
	case ui.HasRole(n, "muted"):
		st.Attr |= Dim
	}
	c.b.Text(r.X, r.Y, r.W, " "+clipText(s, r.W-2)+" ", st)
	return s
}

// say is a chat's input line, a rule of its own colour before the text.
func (c *composer) say(n *ui.Node, r Rect) {
	v, st := str(n, "value"), c.p.fg("text")
	if v == "" {
		v, st = str(n, "placeholder"), c.p.colour("secondary")
		if !st.HasFG {
			st.Attr |= Dim
		}
	}
	mark := c.p.colour("primary")
	mark.Attr |= Bold
	x := r.X + c.b.Text(r.X, r.Y, r.W, "› ", mark)
	c.b.Text(x, r.Y, r.X+r.W-x, clipText(v, r.X+r.W-x), st)
}

// messages is a log with the role "messages": each row {time, tag, tagHue, before, who, whoHue,
// text, runs?}, wrapped with a hanging indent under the time, the newest at the bottom. runs, when
// well formed (see messageRuns), draws the body in colour instead of text.
func (c *composer) messages(n *ui.Node, r Rect) {
	type run struct {
		s  string
		st Style
	}
	type glyph struct {
		r  rune
		st Style
	}
	rows, _ := n.Props["rows"].([]ui.Value)
	dim := c.p.colour("secondary")
	if !dim.HasFG {
		dim.Attr |= Dim
	}
	indent := 6
	if r.W < 30 {
		indent = 1
	}
	var out [][]glyph
	for _, row := range rows {
		m, ok := row.(map[string]ui.Value)
		if !ok {
			continue
		}
		f := func(k string) string {
			if v, ok := m[k]; ok && v != nil {
				return ui.Format(v)
			}
			return ""
		}
		var runs []run
		if t := f("time"); t != "" && indent > 1 {
			runs = append(runs, run{t + " ", dim})
		}
		if t := f("tag"); t != "" {
			st := c.p.colour(hueRole(m["tagHue"]))
			runs = append(runs, run{t, st}, run{" ", dim})
		}
		who := c.p.colour(hueRole(m["whoHue"]))
		who.Attr |= Bold
		runs = append(runs, run{f("before"), c.p.fg("text")}, run{f("who"), who})
		if body, ok := c.p.messageRuns(m["runs"], f("text")); ok {
			for _, br := range body {
				runs = append(runs, run{br.s, br.st})
			}
		} else {
			runs = append(runs, run{f("text"), c.p.fg("text")})
		}
		var all []glyph
		for _, x := range runs {
			for _, ch := range x.s {
				all = append(all, glyph{ch, x.st})
			}
		}
		for first := true; len(all) > 0; first = false {
			w := r.W
			if !first {
				w = max(r.W-indent, 1)
			}
			cut, used, space := len(all), 0, -1
			for i, g := range all {
				if g.r == '\n' {
					cut = i
					break
				}
				if used+RuneWidth(g.r) > w {
					cut = max(i, 1)
					if g.r == ' ' {
						cut = i
					} else if space > 0 {
						cut = space
					}
					break
				}
				if g.r == ' ' && i > indent {
					space = i
				}
				used += RuneWidth(g.r)
			}
			line := all[:cut]
			if !first {
				line = append(make([]glyph, indent), line...)
			}
			out = append(out, line)
			all = all[cut:]
			for len(all) > 0 && (all[0].r == ' ' || all[0].r == '\n') {
				all = all[1:]
			}
		}
	}
	for y, line := range out[max(len(out)-r.H, 0):] {
		x := r.X
		for _, g := range line {
			if g.r == 0 {
				x++
				continue
			}
			x += c.b.Set(x, r.Y+y, g.r, g.st)
		}
	}
}

// Limits on a message's runs: more runs or more text than this is not drawn in colour (the plain
// text is), whatever a package sends.
const (
	maxMessageRuns = 256
	maxMessageText = 8192
)

type styledRun struct {
	s  string
	st Style
}

// messageRuns reads a messages row's optional runs [{text, fg?, bg?, bold?, dim?, italic?,
// underline?, inverse?}] over the theme palette p. fg and bg are an ANSI palette index 0-255
// (clamped) or "#rrggbb"; anything else leaves the part colour. ok is false, and the caller draws
// plain, unless runs is a non-empty list of at most maxMessageRuns objects with a string text
// whose concatenation is exactly plain (and no longer than maxMessageText). Colours become cells
// colours like every other part's, so the renderer's depth reduction and contrast guard apply and
// a monochrome terminal gets none.
func (p palette) messageRuns(v ui.Value, plain string) ([]styledRun, bool) {
	list, ok := v.([]ui.Value)
	if !ok || len(list) == 0 || len(list) > maxMessageRuns || len(plain) > maxMessageText {
		return nil, false
	}
	var out []styledRun
	var all strings.Builder
	for _, e := range list {
		m, ok := e.(map[string]ui.Value)
		if !ok {
			return nil, false
		}
		t, ok := m["text"].(string)
		if !ok {
			return nil, false
		}
		all.WriteString(t)
		if all.Len() > len(plain) {
			return nil, false
		}
		st := p.fg("text")
		if c, ok := runColour(m["fg"]); ok {
			st.FG, st.HasFG = c, true
		}
		if c, ok := runColour(m["bg"]); ok {
			st.BG, st.HasBG = c, true
		}
		flag := func(k string) bool { b, _ := m[k].(bool); return b }
		if flag("bold") {
			st.Attr |= Bold
		}
		if flag("dim") {
			st.Attr |= Dim
		}
		if flag("italic") {
			st.Attr |= Italic
		}
		if flag("underline") {
			st.Attr |= Underline
		}
		if flag("inverse") {
			st.Attr |= Reverse
		}
		out = append(out, styledRun{t, st})
	}
	if all.String() != plain {
		return nil, false
	}
	return out, true
}

// runColour is an ANSI palette index (0-15 the standard colours, 16-255 xterm's cube and greys) or
// a "#rrggbb"; ok is false for anything else.
func runColour(v ui.Value) (display.RGB, bool) {
	switch x := v.(type) {
	case string:
		if len(x) != 7 {
			return display.RGB{}, false
		}
		return hexRGB(x)
	case float64, int:
		f, _ := num(x)
		if math.IsNaN(f) {
			return display.RGB{}, false
		}
		return display.Xterm256(int(min(max(f, 0), 255))), true
	}
	return display.RGB{}, false
}

// centredMap is n with its camera on the middle of the map while the whole floor fits in r: a
// small map is centred in its box, and only a larger one, or one the player has zoomed, follows
// the player.
func centredMap(n *ui.Node, r Rect) *ui.Node {
	view := valMap(n.Props["view"])
	rooms, _ := n.Props["rooms"].([]ui.Value)
	if len(rooms) == 0 || view["follow"] == nil || view["fit"] == false {
		return n
	}
	floor, _ := num(view["z"])
	first := true
	var x0, x1, y0, y1 float64
	for _, rv := range rooms {
		m := valMap(rv)
		if z, _ := num(m["z"]); math.Round(z) != math.Round(floor) {
			continue
		}
		x, _ := num(m["x"])
		y, _ := num(m["y"])
		if first {
			x0, x1, y0, y1, first = x, x, y, y, false
		}
		x0, x1, y0, y1 = min(x0, x), max(x1, x), min(y0, y), max(y1, y)
	}
	mode, _ := view["mode"].(string)
	if mode == "" {
		mode, _ = n.Props["mode"].(string)
	}
	pw, ph := 8, 4
	if mode == "plain" {
		pw, ph = 6, 3
	}
	if first || (int(x1-x0)+1)*pw > r.W || (int(y1-y0)+1)*ph > r.H-1 {
		return n
	}
	out := *n
	out.Props = make(map[string]ui.Value, len(n.Props))
	for k, v := range n.Props {
		out.Props[k] = v
	}
	v := make(map[string]ui.Value, len(view))
	for k, x := range view {
		v[k] = x
	}
	delete(v, "follow")
	v["x"], v["y"] = math.Floor((x0+x1)/2), math.Floor((y0+y1)/2)
	out.Props["view"] = v
	return &out
}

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

// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
)

// Per-kind behaviour of the window model that lives in Go (16 2.14): a gauge's fill and text, a
// two-state button, right-click menus.

func init() {
	computed["gauge"] = func(el *Element, prop string) (ui.Value, bool) {
		if prop != "frac" {
			return nil, false
		}
		return gaugeFrac(el), true
	}
	renderHooks["gauge"] = func(e *Elements, el *Element, n *ui.Node) {
		orient := gaugeOrient(el)
		n.Props["frac"] = gaugeFrac(el)
		n.Props["dir"] = gaugeDirs[orient]
		n.Props["orientation"] = orient // the one name, as kinds.go and ui/catalogue.go have it
		if t := gaugeText(e, el); t != "" {
			n.Props["text"] = t
		}
		for _, p := range []string{"front", "back"} {
			if v, ok := el.Props[p]; ok {
				n.Props[p] = v
			}
		}
	}
	renderHooks["button"] = func(e *Elements, el *Element, n *ui.Node) {
		if t, _ := el.Props["toggle"].(bool); !t || e.value(el, "state") != "down" {
			return
		}
		if v, ok := el.Props["downText"]; ok {
			n.Props["text"] = v
		}
		if v, ok := el.Props["downStyle"]; ok {
			n.Props["style"] = v
		}
	}
	headHooks["button"] = func(e *Elements, el *Element, event string, value ui.Value) bool {
		if event != "click" {
			return false
		}
		if t, _ := el.Props["toggle"].(bool); t {
			next := "down"
			if e.value(el, "state") == "down" {
				next = "up"
			}
			e.apply(el, map[string]ui.Value{"state": next}, "")
			e.emit(ElementEvent{Name: "click", Element: el.Name, Kind: el.Kind, Value: next})
			return true
		}
		return false
	}
	propValidators["menu"] = func(v ui.Value) (ui.Value, error) {
		items, _ := v.([]ui.Value)
		return checkMenu(items, "")
	}
}

var gaugeDirs = map[string]string{"horizontal": "ltr", "vertical": "btt", "goofy": "rtl", "batty": "ttb"}

func num(el *Element, p string, def float64) float64 {
	if f, ok := el.Props[p].(float64); ok {
		return f
	}
	return def
}

func gaugeFrac(el *Element) float64 {
	v, lo, hi := num(el, "value", 0), num(el, "min", 0), num(el, "max", 100)
	if hi <= lo {
		return 0
	}
	return math.Min(math.Max((v-lo)/(hi-lo), 0), 1)
}

func gaugeOrient(el *Element) string {
	if s, ok := el.Props["orientation"].(string); ok && s != "" {
		return s
	}
	return "horizontal"
}

// gaugeText is the text of a gauge element with its placeholders filled in.
func gaugeText(e *Elements, el *Element) string {
	t, _ := el.Props["text"].(string)
	return GaugeText(t, el.Props)
}

// GaugeText fills a gauge's text from its props: {value}, {max}, {min} and {pct} (the whole
// percentage). Every head that draws a gauge's text uses it.
func GaugeText(t string, props map[string]ui.Value) string {
	if !strings.Contains(t, "{") {
		return t
	}
	el := &Element{Props: props}
	r := strings.NewReplacer("{value}", ui.Format(num(el, "value", 0)), "{max}", ui.Format(num(el, "max", 100)),
		"{min}", ui.Format(num(el, "min", 0)), "{pct}", ui.Format(math.Round(gaugeFrac(el)*100)))
	return r.Replace(t)
}

// GaugeView is a gauge drawn on one head: the filled part's box (px and cells, inside the
// gauge's own), the text, and for a terminal the bar as cells with eighth blocks where the
// direction allows them.
type GaugeView struct {
	Frac float64  `json:"frac"`
	Dir  string   `json:"dir"` // ltr | rtl | btt | ttb
	Text string   `json:"text,omitempty"`
	Fill Geometry `json:"fill"`
	Bar  []string `json:"bar,omitempty"` // one string per row of the gauge (terminal)
}

// Gauge returns how a gauge is drawn on a head.
func (e *Elements) Gauge(owner ui.Owner, name, head string) (GaugeView, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return GaugeView{}, err
	}
	if el.Kind != "gauge" {
		return GaugeView{}, fmt.Errorf("wm: %s is a %s, not a gauge", name, el.Kind)
	}
	g, err := e.Layout(owner, name, head)
	if err != nil {
		return GaugeView{}, err
	}
	f := gaugeFrac(el)
	dir := gaugeDirs[gaugeOrient(el)]
	v := GaugeView{Frac: f, Dir: dir, Text: gaugeText(e, el), Fill: g}
	switch dir {
	case "ltr", "rtl":
		v.Fill.W = g.W * f
		v.Fill.Cols = int(math.Round(float64(g.Cols) * f))
		if dir == "rtl" {
			v.Fill.X = g.X + g.W - v.Fill.W
			v.Fill.Col = g.Col + g.Cols - v.Fill.Cols
		}
	default:
		v.Fill.H = g.H * f
		v.Fill.Rows = int(math.Round(float64(g.Rows) * f))
		if dir == "btt" {
			v.Fill.Y = g.Y + g.H - v.Fill.H
			v.Fill.Row = g.Row + g.Rows - v.Fill.Rows
		}
	}
	v.Bar = GaugeBar(f, g.Cols, g.Rows, dir)
	return v, nil
}

// GaugeBar draws a gauge of cols x rows cells filled to frac: eighth blocks for ltr (left to
// right) and btt (bottom to top), whole cells the other two ways (Unicode has no right or top
// partial blocks but the one-eighth ones).
func GaugeBar(frac float64, cols, rows int, dir string) []string {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	frac = math.Min(math.Max(frac, 0), 1)
	out := make([]string, rows)
	switch dir {
	case "ltr", "rtl":
		eighths := int(math.Round(frac * float64(cols) * 8))
		full, part := eighths/8, eighths%8
		var b strings.Builder
		if dir == "rtl" {
			full = int(math.Round(frac * float64(cols)))
			b.WriteString(strings.Repeat(" ", cols-full))
			b.WriteString(strings.Repeat("█", full))
		} else {
			b.WriteString(strings.Repeat("█", full))
			if part > 0 && full < cols {
				b.WriteRune([]rune(" ▏▎▍▌▋▊▉")[part])
				full++
			}
			b.WriteString(strings.Repeat(" ", cols-full))
		}
		for i := range out {
			out[i] = b.String()
		}
	default:
		eighths := int(math.Round(frac * float64(rows) * 8))
		if dir == "ttb" {
			eighths = int(math.Round(frac*float64(rows))) * 8
		}
		full, part := eighths/8, eighths%8
		for r := range rows {
			// rows from the filled end: bottom up for btt, top down for ttb
			i := r
			if dir == "btt" {
				i = rows - 1 - r
			}
			switch {
			case i < full:
				out[r] = strings.Repeat("█", cols)
			case i == full && part > 0:
				out[r] = strings.Repeat(string([]rune(" ▁▂▃▄▅▆▇")[part]), cols)
			default:
				out[r] = strings.Repeat(" ", cols)
			}
		}
	}
	return out
}

// checkMenu checks right-click menu items ({label, id, items, enabled, checked, separator}) and
// gives each item without an id its path of labels ("File/Open").
func checkMenu(items []ui.Value, path string) (ui.Value, error) {
	out := make([]ui.Value, 0, len(items))
	for i, it := range items {
		m, ok := it.(map[string]ui.Value)
		if !ok {
			return nil, fmt.Errorf("wm: menu item %d is not a table", i+1)
		}
		c := cloneProps(m)
		if sep, _ := c["separator"].(bool); sep {
			out = append(out, c)
			continue
		}
		label, _ := c["label"].(string)
		if label == "" {
			return nil, fmt.Errorf("wm: menu item %d has no label", i+1)
		}
		id, _ := c["id"].(string)
		if id == "" {
			id = strings.TrimPrefix(path+"/"+label, "/")
			c["id"] = id
		}
		if sub, ok := c["items"].([]ui.Value); ok {
			v, err := checkMenu(sub, id)
			if err != nil {
				return nil, err
			}
			c["items"] = v
		} else if c["items"] != nil {
			return nil, errors.New("wm: a menu item's items is a list")
		}
		out = append(out, c)
	}
	return out, nil
}

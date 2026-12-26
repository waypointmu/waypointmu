// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"math"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/qss"
)

// properties handed to the graphical client's style as written, once found harmless
var passed = []string{"box-shadow", "text-shadow", "opacity", "letter-spacing", "line-height", "white-space", "text-overflow",
	"border-top", "border-right", "border-bottom", "border-left", "border-top-color", "border-right-color", "border-bottom-color",
	"border-left-color", "outline", "box-sizing", "filter", "cursor", "vertical-align", "background-size", "background-position",
	"background-repeat", "font-variant"}

func safeValue(v string) bool {
	l := strings.ToLower(v)
	return len(v) <= 512 && !strings.ContainsAny(l, "<>\\{};@") && !strings.Contains(l, "url(") && !strings.Contains(l, "expression(") &&
		!strings.Contains(l, "javascript:") && !strings.Contains(l, "image(") && !strings.Contains(l, "image-set(")
}

// colour is a CSS colour as #rrggbb.
func colour(v string) (string, bool) {
	if v == "" {
		return "", false
	}
	c, ok := qss.ParseColor(v)
	if !ok || c.A == 0 {
		return "", false
	}
	return c.Hex(), true
}

func cleanFont(v string) string {
	first, _, _ := strings.Cut(v, ",")
	first = strings.Trim(strings.TrimSpace(first), `"'`)
	if len(first) > 64 || !safeValue(first) {
		return ""
	}
	return first
}

// gradient reads the colour stops of a linear or radial gradient.
func gradient(v string) []qss.Stop {
	open := strings.IndexByte(v, '(')
	end := strings.LastIndexByte(v, ')')
	if open < 0 || end <= open || !strings.HasSuffix(strings.ToLower(strings.TrimSpace(v[:open])), "gradient") {
		return nil
	}
	var stops []qss.Stop
	var at []float64
	for _, part := range splitList(v[open+1:end], ',') {
		f := splitValue(part)
		if len(f) == 0 {
			continue
		}
		c, ok := qss.ParseColor(f[0])
		if !ok {
			continue // the direction
		}
		p := math.NaN()
		if len(f) > 1 {
			if x, ok := percent(f[1]); ok {
				p = x / 100
			}
		}
		stops, at = append(stops, qss.Stop{Color: c}), append(at, p)
		if len(stops) >= 16 {
			break
		}
	}
	for i := range stops {
		switch {
		case !math.IsNaN(at[i]):
			stops[i].At = at[i]
		case len(stops) > 1:
			stops[i].At = float64(i) / float64(len(stops)-1)
		}
	}
	return stops
}

func angleOf(v string) string {
	open := strings.IndexByte(v, '(')
	if open < 0 {
		return ""
	}
	first := strings.ToLower(strings.TrimSpace(splitList(v[open+1:], ',')[0]))
	if d, ok := strings.CutSuffix(first, "deg"); ok {
		if _, err := strconv.ParseFloat(d, 64); err == nil {
			return first + ", "
		}
	}
	switch first {
	case "to right", "to left", "to top", "to bottom", "to top right", "to top left", "to bottom right", "to bottom left":
		return first + ", "
	}
	return ""
}

// styleValue is a computed style as a component's style prop (the ui/qss value), or nil.
func styleValue(st style) map[string]ui.Value {
	var b strings.Builder
	add := func(k, v string) {
		if v != "" && safeValue(v) {
			b.WriteString(k + ":" + v + ";")
		}
	}
	col := func(k string) {
		if _, ok := qss.ParseColor(st[k]); ok {
			add(k, st[k])
		}
	}
	col("color")
	col("background-color")
	if s := st["border-style"]; s != "" && s != "none" && s != "hidden" {
		w := st["border-width"]
		if w == "" {
			w = "3px"
		}
		add("border-width", w)
		add("border-style", s)
		col("border-color")
	}
	add("border-radius", st["border-radius"])
	if v := st["font-size"]; v != "" && v != "16px" {
		add("font-size", v)
	}
	if f := cleanFont(st["font-family"]); f != "" {
		add("font-family", f)
	}
	for _, k := range []string{"font-weight", "font-style", "text-decoration", "text-align", "padding-top", "padding-right", "padding-bottom",
		"padding-left", "margin-top", "margin-right", "margin-bottom", "margin-left"} {
		add(k, st[k])
	}
	m := map[string]ui.Value{}
	if b.Len() > 0 {
		if v := qss.Parse(b.String()).Normal.Value(); v != nil {
			m = v
		}
	}
	css, _ := m["css"].(map[string]ui.Value)
	put := func(k, v string) {
		if css == nil {
			css = map[string]ui.Value{}
		}
		css[k] = v
	}
	for _, k := range passed {
		if v := st[k]; v != "" && safeValue(v) {
			put(k, v)
		}
	}
	if img := st["background-image"]; img != "" {
		if stops := gradient(img); len(stops) > 0 {
			var parts []string
			var list []ui.Value
			for _, s := range stops {
				parts = append(parts, s.Color.CSS()+" "+strconv.FormatFloat(math.Round(s.At*1000)/10, 'f', -1, 64)+"%")
				list = append(list, map[string]ui.Value{"at": s.At, "color": s.Color.Hex()})
			}
			kind, dir := "linear-gradient", angleOf(img)
			if strings.HasPrefix(strings.ToLower(img), "radial") {
				kind, dir = "radial-gradient", ""
			}
			put("background", kind+"("+dir+strings.Join(parts, ", ")+")")
			m["gradient"] = list
			if _, has := m["bg"]; !has {
				m["bg"], m["bg_a"] = stops[0].Color.Hex(), float64(stops[0].Color.A)
			}
		} else if u, ok := strings.CutPrefix(img, "url("); ok {
			u = strings.Trim(strings.TrimSuffix(u, ")"), ` "'`)
			if strings.HasPrefix(strings.ToLower(u), "data:image/") && !strings.ContainsAny(u, "\"\\)\n") {
				put("background-image", `url("`+u+`")`)
				m["image"] = u
			}
		}
	}
	if len(css) > 0 {
		m["css"] = css
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// paint is styleValue with what :hover changes.
func paint(st, hover style) ui.Value {
	m := styleValue(st)
	if len(hover) > 0 {
		if h := styleValue(hover); h != nil {
			if m == nil {
				m = map[string]ui.Value{}
			}
			m["hover"] = h
		}
	}
	if m == nil {
		return nil
	}
	return m
}

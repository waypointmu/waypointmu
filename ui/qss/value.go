// SPDX-License-Identifier: GPL-3.0-or-later

package qss

// The JSON shapes the parsed forms take as widget props (ui.Value), so the engine writes them once
// and every front end reads the same keys:
//
//	style: {"bg": "#rrggbb", "bg_a": 0-255, "fg": "#rrggbb", "border": {"w": px, "style": "solid",
//	        "color": "#rrggbb", "radius": px}, "size": pt, "font": name, "bold": true, "italic": true,
//	        "underline": true, "align": "center", "valign": "middle", "image": path,
//	        "pad": [t, r, b, l], "gradient": [{"at": 0-1, "color": "#rrggbb"}], "css": {decl: value}}
//	runs:  [{"t": text, "fg": "#rrggbb", "bg": "#rrggbb", "b": true, "i": true, "u": true, "s": true,
//	        "size": pt, "font": name, "link": href}]

// Value is the style as a prop value (nil when empty).
func (st Style) Value() map[string]any {
	m := map[string]any{}
	if st.Bg != nil {
		m["bg"] = st.Bg.Hex()
		m["bg_a"] = float64(st.Bg.A)
	}
	if st.Fg != nil {
		m["fg"] = st.Fg.Hex()
	}
	if b := st.Border; b != nil && (b.Width > 0 || b.Radius > 0) {
		bm := map[string]any{"w": b.Width, "radius": b.Radius}
		if b.Style != "" {
			bm["style"] = b.Style
		}
		if b.Color != nil {
			bm["color"] = b.Color.Hex()
		}
		m["border"] = bm
	}
	if st.FontSize > 0 {
		m["size"] = st.FontSize
	}
	if st.Font != "" {
		m["font"] = st.Font
	}
	if st.Bold {
		m["bold"] = true
	}
	if st.Italic {
		m["italic"] = true
	}
	if st.Under {
		m["underline"] = true
	}
	if st.Align != "" {
		m["align"] = st.Align
	}
	if st.VAlign != "" {
		m["valign"] = st.VAlign
	}
	if st.Image != "" {
		m["image"] = st.Image
	}
	if st.Padding != [4]float64{} {
		m["pad"] = []any{st.Padding[0], st.Padding[1], st.Padding[2], st.Padding[3]}
	}
	if len(st.Gradient) > 0 {
		var g []any
		for _, s := range st.Gradient {
			g = append(g, map[string]any{"at": s.At, "color": s.Color.Hex()})
		}
		m["gradient"] = g
	}
	if len(st.CSS) > 0 {
		css := map[string]any{}
		for k, v := range st.CSS {
			css[k] = v
		}
		m["css"] = css
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// RunsValue is a line of runs as a prop value.
func RunsValue(runs []Run) []any {
	out := make([]any, 0, len(runs))
	for _, r := range runs {
		m := map[string]any{"t": r.Text}
		if r.Fg != nil {
			m["fg"] = r.Fg.Hex()
		}
		if r.Bg != nil && r.Bg.A > 0 {
			m["bg"] = r.Bg.Hex()
		}
		if r.Bold {
			m["b"] = true
		}
		if r.Italic {
			m["i"] = true
		}
		if r.Under {
			m["u"] = true
		}
		if r.Strike {
			m["s"] = true
		}
		if r.Size > 0 {
			m["size"] = r.Size
		}
		if r.Font != "" {
			m["font"] = r.Font
		}
		if r.Link != "" {
			m["link"] = r.Link
		}
		out = append(out, m)
	}
	return out
}

// RunsFrom reads a line of runs back from a prop value (front ends). Unknown shapes give nil.
func RunsFrom(v any) []Run {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []Run
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		r := Run{}
		r.Text, _ = m["t"].(string)
		r.Fg = colorProp(m["fg"])
		r.Bg = colorProp(m["bg"])
		r.Bold, _ = m["b"].(bool)
		r.Italic, _ = m["i"].(bool)
		r.Under, _ = m["u"].(bool)
		r.Strike, _ = m["s"].(bool)
		r.Size, _ = m["size"].(float64)
		r.Font, _ = m["font"].(string)
		r.Link, _ = m["link"].(string)
		out = append(out, r)
	}
	return out
}

// StyleFrom reads a style back from a prop value (front ends).
func StyleFrom(v any) Style {
	m, ok := v.(map[string]any)
	if !ok {
		return Style{}
	}
	st := Style{}
	st.Bg = colorProp(m["bg"])
	if st.Bg != nil {
		if a, ok := m["bg_a"].(float64); ok {
			st.Bg.A = clamp(a)
		}
	}
	st.Fg = colorProp(m["fg"])
	if bm, ok := m["border"].(map[string]any); ok {
		b := &Border{}
		b.Width, _ = bm["w"].(float64)
		b.Radius, _ = bm["radius"].(float64)
		b.Style, _ = bm["style"].(string)
		b.Color = colorProp(bm["color"])
		st.Border = b
	}
	st.FontSize, _ = m["size"].(float64)
	st.Font, _ = m["font"].(string)
	st.Bold, _ = m["bold"].(bool)
	st.Italic, _ = m["italic"].(bool)
	st.Under, _ = m["underline"].(bool)
	st.Align, _ = m["align"].(string)
	st.VAlign, _ = m["valign"].(string)
	st.Image, _ = m["image"].(string)
	if pad, ok := m["pad"].([]any); ok && len(pad) == 4 {
		for i := range 4 {
			st.Padding[i], _ = pad[i].(float64)
		}
	}
	if g, ok := m["gradient"].([]any); ok {
		for _, e := range g {
			if sm, ok := e.(map[string]any); ok {
				at, _ := sm["at"].(float64)
				if c := colorProp(sm["color"]); c != nil {
					st.Gradient = append(st.Gradient, Stop{At: at, Color: *c})
				}
			}
		}
	}
	if css, ok := m["css"].(map[string]any); ok {
		st.CSS = map[string]string{}
		for k, v := range css {
			if s, ok := v.(string); ok {
				st.CSS[k] = s
			}
		}
	}
	return st
}

func colorProp(v any) *Color {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	c, ok := ParseColor(s)
	if !ok {
		return nil
	}
	return &c
}

// Merge returns st with over's set fields on top (a hover rule, a later stylesheet).
func (st Style) Merge(over Style) Style {
	out := st
	if over.Bg != nil {
		out.Bg = over.Bg
	}
	if over.Gradient != nil {
		out.Gradient = over.Gradient
	}
	if over.Fg != nil {
		out.Fg = over.Fg
	}
	if over.Border != nil {
		out.Border = over.Border
	}
	if over.FontSize > 0 {
		out.FontSize = over.FontSize
	}
	if over.Font != "" {
		out.Font = over.Font
	}
	out.Bold = out.Bold || over.Bold
	out.Italic = out.Italic || over.Italic
	out.Under = out.Under || over.Under
	if over.Align != "" {
		out.Align = over.Align
	}
	if over.VAlign != "" {
		out.VAlign = over.VAlign
	}
	if over.Image != "" {
		out.Image = over.Image
	}
	if over.Padding != [4]float64{} {
		out.Padding = over.Padding
	}
	if over.MinW != 0 {
		out.MinW = over.MinW
	}
	if over.MinH != 0 {
		out.MinH = over.MinH
	}
	if len(over.CSS) > 0 {
		css := map[string]string{}
		for k, v := range st.CSS {
			css[k] = v
		}
		for k, v := range over.CSS {
			css[k] = v
		}
		out.CSS = css
	}
	return out
}

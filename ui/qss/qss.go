// SPDX-License-Identifier: GPL-3.0-or-later

// Package qss reads the two styling languages Mudlet scripts hand to labels and consoles: Qt style
// sheets (setLabelStyleSheet, Geyser's setStyleSheet) and Qt's rich-text HTML subset (echo to a
// label). It turns them into the subset WaypointMU's front ends honour (docs/design/14, "UI"):
//
//   - Style: the declarations as plain values (colours as #rrggbb plus alpha, sizes in px or pt,
//     alignment, border, image) that a cell renderer can use, and CSS, the same subset as standard
//     CSS declarations for the WaypointMU Client (which applies them to the widget as they are).
//   - Rich text: lines of styled runs (Run) with the block's alignment.
//
// Anything outside the subset is dropped, never passed through: the GUI never sees a declaration or
// a tag it was not meant to (no url() outside background images, no positioning, no scripts).
package qss

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Color is an sRGB colour with alpha (255 opaque).
type Color struct {
	R, G, B, A uint8
}

// Hex is #rrggbb (alpha dropped).
func (c Color) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// CSS is the colour as CSS: #rrggbb when opaque, else rgba().
func (c Color) CSS() string {
	if c.A == 255 {
		return c.Hex()
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%s)", c.R, c.G, c.B, strconv.FormatFloat(float64(c.A)/255, 'f', 3, 64))
}

// Border is a box border.
type Border struct {
	Width  float64 // px
	Style  string  // solid, dashed, dotted, double, none
	Color  *Color
	Radius float64 // px
}

// Style is the honoured subset of one rule (or of a declaration list without selectors).
type Style struct {
	Bg       *Color     // background-color, background (a colour), or a gradient's first stop
	Gradient []Stop     // qlineargradient / qradialgradient stops (the GUI draws them; cells use Bg)
	Fg       *Color     // color
	Border   *Border    // border, border-width/-style/-color/-radius
	FontSize float64    // pt (font-size in pt; px converted at 0.75 pt per px)
	Font     string     // font-family
	Bold     bool       // font-weight: bold / >= 600
	Italic   bool       // font-style: italic
	Under    bool       // text-decoration: underline
	Align    string     // left | center | right (qproperty-alignment, text-align)
	VAlign   string     // top | middle | bottom (qproperty-alignment)
	Image    string     // background-image / border-image / image url()
	Padding  [4]float64 // px: top right bottom left
	Margin   [4]float64
	MinW     float64           // min-width, px (Qt grows a widget to it)
	MinH     float64           // min-height, px
	CSS      map[string]string // the same subset as standard CSS, for the GUI
}

// Stop is one gradient stop.
type Stop struct {
	At    float64
	Color Color
}

// Sheet is a parsed style sheet: the normal rule and the :hover rule (labels change on hover).
type Sheet struct {
	Normal Style
	Hover  *Style
}

// Parse reads a Qt style sheet. Without braces the whole text is one declaration list (Mudlet's
// usual form); with selectors, rules for the widget itself (QLabel, QWidget, QFrame, *, or a bare
// block) form Normal and their :hover variants Hover. Other pseudo-states and sub-controls are
// ignored.
func Parse(sheet string) Sheet {
	sheet = stripComments(sheet)
	if !strings.Contains(sheet, "{") {
		return Sheet{Normal: decls(sheet)}
	}
	var normal, hover []string
	rest := sheet
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			break
		}
		closeAt := strings.IndexByte(rest[open:], '}')
		if closeAt < 0 {
			closeAt = len(rest) - open
		}
		sel := strings.TrimSpace(rest[:open])
		body := rest[open+1 : open+closeAt]
		if open+closeAt+1 <= len(rest) {
			rest = rest[open+closeAt+1:]
		} else {
			rest = ""
		}
		for _, s := range strings.Split(sel, ",") {
			s = strings.TrimSpace(s)
			base, pseudo, _ := strings.Cut(s, ":")
			if strings.Contains(base, "::") || strings.HasPrefix(pseudo, ":") {
				continue // sub-control
			}
			if !selfSelector(base) {
				continue
			}
			switch strings.ToLower(pseudo) {
			case "":
				normal = append(normal, body)
			case "hover":
				hover = append(hover, body)
			}
			break
		}
	}
	out := Sheet{Normal: decls(strings.Join(normal, ";"))}
	if len(hover) > 0 {
		h := decls(strings.Join(append(append([]string{}, normal...), hover...), ";"))
		out.Hover = &h
	}
	return out
}

func selfSelector(s string) bool {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "#. "); i >= 0 {
		s = s[:i]
	}
	switch strings.ToLower(s) {
	case "", "*", "qlabel", "qwidget", "qframe", "qplaintextedit", "qtextedit", "qlineedit", "qscrollarea", "qmainwindow", "qdockwidget":
		return true
	}
	return false
}

func stripComments(s string) string {
	for {
		i := strings.Index(s, "/*")
		if i < 0 {
			return s
		}
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			return s[:i]
		}
		s = s[:i] + s[i+2+j+2:]
	}
}

// splitDecls splits on ';' outside parentheses (rgba(...), url(...), gradients).
func splitDecls(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func decls(s string) Style {
	st := Style{CSS: map[string]string{}}
	for _, d := range splitDecls(s) {
		k, v, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		v = strings.TrimSpace(strings.TrimSuffix(v, "!important"))
		st.apply(k, v)
	}
	if len(st.CSS) == 0 {
		st.CSS = nil
	}
	return st
}

func (st *Style) border() *Border {
	if st.Border == nil {
		st.Border = &Border{}
	}
	return st.Border
}

func (st *Style) apply(k, v string) {
	lv := strings.ToLower(v)
	switch k {
	case "background-color", "background":
		if strings.HasPrefix(lv, "url(") {
			if u := urlOf(v); u != "" {
				st.Image = u
				st.CSS["background-image"] = "url(\"" + cssEscape(u) + "\")"
			}
			return
		}
		if stops, ok := Gradient(v); ok {
			st.Gradient = stops
			c := stops[0].Color
			st.Bg = &c
			st.CSS["background"] = gradientCSS(lv, stops)
			return
		}
		if c, ok := ParseColor(v); ok {
			st.Bg = &c
			st.CSS["background-color"] = c.CSS()
		}
	case "color":
		if c, ok := ParseColor(v); ok {
			st.Fg = &c
			st.CSS["color"] = c.CSS()
		}
	case "background-image", "border-image", "image":
		if u := urlOf(v); u != "" {
			st.Image = u
			st.CSS["background-image"] = "url(\"" + cssEscape(u) + "\")"
			st.CSS["background-size"] = "100% 100%"
		}
	case "border":
		for _, part := range fields(v) {
			lp := strings.ToLower(part)
			switch {
			case isBorderStyle(lp):
				st.border().Style = lp
			case lengthLike(lp):
				st.border().Width = Px(lp)
			default:
				if c, ok := ParseColor(part); ok {
					st.border().Color = &c
				}
			}
		}
		st.borderCSS()
	case "border-width":
		st.border().Width = Px(firstField(v))
		st.borderCSS()
	case "border-style":
		if isBorderStyle(lv) {
			st.border().Style = lv
			st.borderCSS()
		}
	case "border-color":
		if c, ok := ParseColor(firstField(v)); ok {
			st.border().Color = &c
			st.borderCSS()
		}
	case "border-radius":
		st.border().Radius = Px(firstField(v))
		st.CSS["border-radius"] = fmtPx(st.Border.Radius)
	case "font-size":
		if strings.HasSuffix(lv, "px") {
			st.FontSize = Px(lv) * 0.75
		} else if n, ok := number(strings.TrimSuffix(lv, "pt")); ok {
			st.FontSize = n
		}
		if st.FontSize > 0 {
			st.CSS["font-size"] = strconv.FormatFloat(st.FontSize, 'f', -1, 64) + "pt"
		}
	case "font-family":
		st.Font = strings.Trim(v, `"' `)
		st.CSS["font-family"] = "\"" + cssEscape(st.Font) + "\""
	case "font-weight":
		n, isNum := number(lv)
		st.Bold = lv == "bold" || lv == "bolder" || (isNum && n >= 600)
		if st.Bold {
			st.CSS["font-weight"] = "bold"
		}
	case "font-style":
		st.Italic = lv == "italic" || lv == "oblique"
		if st.Italic {
			st.CSS["font-style"] = "italic"
		}
	case "font":
		for _, part := range fields(lv) {
			switch {
			case part == "bold":
				st.Bold = true
				st.CSS["font-weight"] = "bold"
			case part == "italic":
				st.Italic = true
				st.CSS["font-style"] = "italic"
			case strings.HasSuffix(part, "pt") || strings.HasSuffix(part, "px"):
				st.apply("font-size", part)
			}
		}
	case "text-decoration":
		st.Under = strings.Contains(lv, "underline")
		if st.Under {
			st.CSS["text-decoration"] = "underline"
		}
	case "qproperty-alignment", "text-align":
		for _, part := range strings.FieldsFunc(lv, func(r rune) bool { return r == '|' || r == ' ' || r == '\'' || r == '"' }) {
			part = strings.TrimPrefix(part, "qt::")
			switch part {
			case "alignleft", "left":
				st.Align = "left"
			case "alignright", "right":
				st.Align = "right"
			case "alignhcenter", "center":
				st.Align = "center"
			case "aligncenter":
				st.Align, st.VAlign = "center", "middle"
			case "aligntop", "top":
				st.VAlign = "top"
			case "alignbottom", "bottom":
				st.VAlign = "bottom"
			case "alignvcenter":
				st.VAlign = "middle"
			}
		}
		if st.Align != "" {
			st.CSS["text-align"] = st.Align
		}
		if st.VAlign != "" {
			st.CSS["vertical-align"] = st.VAlign
		}
	case "padding", "margin":
		box := boxOf(v)
		if k == "padding" {
			st.Padding = box
		} else {
			st.Margin = box
		}
		st.CSS[k] = fmtBox(box)
	case "padding-top", "padding-right", "padding-bottom", "padding-left", "margin-top", "margin-right", "margin-bottom", "margin-left":
		prop, side, _ := strings.Cut(k, "-")
		i := map[string]int{"top": 0, "right": 1, "bottom": 2, "left": 3}[side]
		if prop == "padding" {
			st.Padding[i] = Px(v)
		} else {
			st.Margin[i] = Px(v)
		}
		st.CSS[k] = fmtPx(Px(v))
	case "min-width", "min-height":
		if k == "min-width" {
			st.MinW = Px(v)
		} else {
			st.MinH = Px(v)
		}
		st.CSS[k] = fmtPx(Px(v))
	}
}

func (st *Style) borderCSS() {
	b := st.Border
	style := b.Style
	if style == "" {
		style = "solid"
	}
	if b.Width <= 0 || style == "none" {
		st.CSS["border"] = "none"
		return
	}
	col := "currentColor"
	if b.Color != nil {
		col = b.Color.CSS()
	}
	st.CSS["border"] = fmtPx(b.Width) + " " + style + " " + col
}

func isBorderStyle(s string) bool {
	switch s {
	case "solid", "dashed", "dotted", "double", "none", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func lengthLike(s string) bool {
	_, ok := number(strings.TrimSuffix(strings.TrimSuffix(s, "px"), "pt"))
	return ok
}

// fields splits on spaces outside parentheses.
func fields(s string) []string {
	var out []string
	depth, start := 0, -1
	for i, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case (r == ' ' || r == '\t' || r == '\n') && depth == 0:
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

func firstField(s string) string {
	if f := fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

func number(s string) (float64, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

// Px reads a length as px ("4px", "3pt" at 4/3 px per pt, "2em" at 16 px, a bare number as px).
func Px(s string) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.HasSuffix(s, "px"):
		n, _ := number(s[:len(s)-2])
		return n
	case strings.HasSuffix(s, "pt"):
		n, _ := number(s[:len(s)-2])
		return n * 4 / 3
	case strings.HasSuffix(s, "em"):
		n, _ := number(s[:len(s)-2])
		return n * 16
	}
	n, _ := number(s)
	return n
}

func fmtPx(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "px" }

func boxOf(s string) [4]float64 {
	f := fields(s)
	var v []float64
	for _, x := range f {
		v = append(v, Px(x))
	}
	switch len(v) {
	case 0:
		return [4]float64{}
	case 1:
		return [4]float64{v[0], v[0], v[0], v[0]}
	case 2:
		return [4]float64{v[0], v[1], v[0], v[1]}
	case 3:
		return [4]float64{v[0], v[1], v[2], v[1]}
	}
	return [4]float64{v[0], v[1], v[2], v[3]}
}

func fmtBox(b [4]float64) string {
	return fmtPx(b[0]) + " " + fmtPx(b[1]) + " " + fmtPx(b[2]) + " " + fmtPx(b[3])
}

func urlOf(v string) string {
	lv := strings.ToLower(v)
	i := strings.Index(lv, "url(")
	if i < 0 {
		return ""
	}
	rest := v[i+4:]
	j := strings.LastIndexByte(rest, ')')
	if j < 0 {
		return ""
	}
	return strings.Trim(strings.TrimSpace(rest[:j]), `"'`)
}

func cssEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ", "\r", " ", "<", "", ">", "")
	return r.Replace(s)
}

// Gradient reads qlineargradient(...) or qradialgradient(...) stops.
func Gradient(v string) ([]Stop, bool) {
	lv := strings.ToLower(strings.TrimSpace(v))
	if !strings.HasPrefix(lv, "qlineargradient(") && !strings.HasPrefix(lv, "qradialgradient(") && !strings.HasPrefix(lv, "qconicalgradient(") {
		return nil, false
	}
	open := strings.IndexByte(v, '(')
	end := strings.LastIndexByte(v, ')')
	if end <= open {
		return nil, false
	}
	var stops []Stop
	for _, part := range splitTop(v[open+1:end], ',') {
		k, val, ok := strings.Cut(strings.TrimSpace(part), ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "stop") {
			continue
		}
		f := fields(strings.TrimSpace(val))
		if len(f) < 2 {
			continue
		}
		at, ok1 := number(f[0])
		c, ok2 := ParseColor(strings.Join(f[1:], " "))
		if ok1 && ok2 {
			stops = append(stops, Stop{At: at, Color: c})
		}
	}
	return stops, len(stops) > 0
}

func gradientCSS(lv string, stops []Stop) string {
	var b strings.Builder
	if strings.HasPrefix(lv, "qradialgradient(") {
		b.WriteString("radial-gradient(")
	} else {
		dir := "to bottom"
		x1, y1, x2, y2 := gradArg(lv, "x1"), gradArg(lv, "y1"), gradArg(lv, "x2"), gradArg(lv, "y2")
		if math.Abs(x2-x1) > math.Abs(y2-y1) {
			dir = "to right"
			if x2 < x1 {
				dir = "to left"
			}
		} else if y2 < y1 {
			dir = "to top"
		}
		b.WriteString("linear-gradient(" + dir)
	}
	for i, s := range stops {
		if i > 0 || !strings.HasPrefix(lv, "qradialgradient(") {
			b.WriteString(", ")
		}
		b.WriteString(s.Color.CSS() + " " + strconv.FormatFloat(s.At*100, 'f', -1, 64) + "%")
	}
	b.WriteString(")")
	return b.String()
}

func gradArg(lv, name string) float64 {
	for _, part := range splitTop(lv[strings.IndexByte(lv, '(')+1:], ',') {
		k, v, ok := strings.Cut(strings.TrimSpace(part), ":")
		if ok && strings.TrimSpace(k) == name {
			n, _ := number(strings.TrimSpace(v))
			return n
		}
	}
	return 0
}

// splitTop splits on sep outside parentheses.
func splitTop(s string, sep rune) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// ParseColor reads a Qt/CSS colour: #rgb, #rrggbb, #aarrggbb (Qt's order), rgb(), rgba() (alpha
// 0-255, or 0-1 when fractional, or a percentage), hsl()/hsla() and the SVG names, transparent.
func ParseColor(s string) (Color, bool) {
	s = strings.TrimSpace(s)
	ls := strings.ToLower(s)
	if ls == "transparent" || ls == "none" {
		return Color{}, true
	}
	if strings.HasPrefix(ls, "#") {
		h := ls[1:]
		hexv := func(x string) (uint8, bool) {
			v, err := strconv.ParseUint(x, 16, 8)
			return uint8(v), err == nil
		}
		switch len(h) {
		case 3:
			r, ok1 := hexv(h[0:1] + h[0:1])
			g, ok2 := hexv(h[1:2] + h[1:2])
			b, ok3 := hexv(h[2:3] + h[2:3])
			return Color{r, g, b, 255}, ok1 && ok2 && ok3
		case 6:
			r, ok1 := hexv(h[0:2])
			g, ok2 := hexv(h[2:4])
			b, ok3 := hexv(h[4:6])
			return Color{r, g, b, 255}, ok1 && ok2 && ok3
		case 8:
			a, ok0 := hexv(h[0:2])
			r, ok1 := hexv(h[2:4])
			g, ok2 := hexv(h[4:6])
			b, ok3 := hexv(h[6:8])
			return Color{r, g, b, a}, ok0 && ok1 && ok2 && ok3
		}
		return Color{}, false
	}
	if i := strings.IndexByte(ls, '('); i > 0 && strings.HasSuffix(ls, ")") {
		fn := strings.TrimSpace(ls[:i])
		args := strings.FieldsFunc(ls[i+1:len(ls)-1], func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
		comp := func(x string, max float64) (float64, bool) {
			if strings.HasSuffix(x, "%") {
				n, ok := number(x[:len(x)-1])
				return n / 100 * max, ok
			}
			return number(x)
		}
		alpha := func(x string) (uint8, bool) {
			if strings.HasSuffix(x, "%") {
				n, ok := number(x[:len(x)-1])
				return clamp(n / 100 * 255), ok
			}
			n, ok := number(x)
			if ok && n <= 1 && strings.Contains(x, ".") {
				n *= 255
			}
			return clamp(n), ok
		}
		switch fn {
		case "rgb", "rgba":
			if len(args) < 3 {
				return Color{}, false
			}
			r, ok1 := comp(args[0], 255)
			g, ok2 := comp(args[1], 255)
			b, ok3 := comp(args[2], 255)
			c := Color{clamp(r), clamp(g), clamp(b), 255}
			if len(args) > 3 {
				a, ok := alpha(args[3])
				if !ok {
					return Color{}, false
				}
				c.A = a
			}
			return c, ok1 && ok2 && ok3
		case "hsl", "hsla", "hsv", "hsva":
			if len(args) < 3 {
				return Color{}, false
			}
			h, ok1 := number(strings.TrimSuffix(args[0], "deg"))
			sv, ok2 := comp(args[1], 1)
			lv, ok3 := comp(args[2], 1)
			if !strings.HasSuffix(args[1], "%") {
				sv /= 255
			}
			if !strings.HasSuffix(args[2], "%") {
				lv /= 255
			}
			var r, g, b float64
			if strings.HasPrefix(fn, "hsl") {
				r, g, b = hsl(h, sv, lv)
			} else {
				r, g, b = hsv(h, sv, lv)
			}
			c := Color{clamp(r * 255), clamp(g * 255), clamp(b * 255), 255}
			if len(args) > 3 {
				a, ok := alpha(args[3])
				if !ok {
					return Color{}, false
				}
				c.A = a
			}
			return c, ok1 && ok2 && ok3
		}
		return Color{}, false
	}
	if rgb, ok := named[strings.ReplaceAll(ls, " ", "")]; ok {
		return Color{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255}, true
	}
	return Color{}, false
}

func clamp(v float64) uint8 { return uint8(math.Round(math.Max(0, math.Min(255, v)))) }

func hsl(h, s, l float64) (float64, float64, float64) {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 360
	if s == 0 {
		return l, l, l
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	f := func(t float64) float64 {
		t = math.Mod(t+1, 1)
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return f(h + 1.0/3), f(h), f(h - 1.0/3)
}

func hsv(h, s, v float64) (float64, float64, float64) {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 60
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h, 2)-1))
	var r, g, b float64
	switch int(h) {
	case 0:
		r, g, b = c, x, 0
	case 1:
		r, g, b = x, c, 0
	case 2:
		r, g, b = 0, c, x
	case 3:
		r, g, b = 0, x, c
	case 4:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	m := v - c
	return r + m, g + m, b + m
}

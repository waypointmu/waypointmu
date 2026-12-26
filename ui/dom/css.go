// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"slices"
	"strconv"
	"strings"
)

const (
	maxRules    = 4000
	maxDecls    = 40_000
	maxValue    = 4096
	maxVarDepth = 10
)

type decl struct {
	name, val string
	important bool
}

type rule struct {
	sel   selector
	decls []decl
	order int
}

type stylesheet struct {
	// rules by what their last part names ("#id", ".class", "tag", "*")
	byKey map[string][]*rule
}

// The properties that have an effect; anything else is listed by Unsupported.
var (
	// read by Compile into the component's place and kind
	layoutProps = []string{"display", "visibility", "flex-direction", "flex-wrap", "flex-grow", "flex-shrink", "flex-basis",
		"justify-content", "align-items", "align-self", "order", "row-gap", "column-gap", "width", "height", "min-width",
		"min-height", "max-width", "max-height", "grid-template-columns", "overflow", "overflow-x", "overflow-y", "position",
		"list-style", "list-style-type", "content"}
	// read by Compile into the component's style
	paintProps = []string{"color", "background-color", "background-image", "background-size", "background-position",
		"background-repeat", "border-width", "border-style", "border-color", "border-radius", "border-top", "border-right",
		"border-bottom", "border-left", "border-top-color", "border-right-color", "border-bottom-color", "border-left-color",
		"outline", "box-shadow", "box-sizing", "text-shadow", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"margin-top", "margin-right", "margin-bottom", "margin-left", "font-size", "font-weight", "font-family", "font-style",
		"font-variant", "letter-spacing", "line-height", "text-align", "text-transform", "text-decoration", "text-overflow",
		"white-space", "opacity", "cursor", "vertical-align", "filter"}
	inherited = []string{"color", "font-size", "font-weight", "font-family", "font-style", "font-variant", "letter-spacing",
		"line-height", "text-align", "text-transform", "white-space", "cursor", "visibility", "list-style", "list-style-type",
		"text-shadow"}
	shorthands = []string{"background", "border", "padding", "margin", "flex", "gap", "font", "flex-flow", "grid-gap"}
)

// Properties and Selectors say what CSS is read: dom.unsupported() reports the rest.
func SupportedProperties() []string {
	out := slices.Concat(layoutProps, paintProps, shorthands)
	slices.Sort(out)
	return out
}

// Limitations are what dom never does, whatever a page says.
func Limitations() []string {
	return []string{
		"no layout or measurement: offsetWidth, clientHeight, getBoundingClientRect and the like do not exist",
		"scripts, on<event> attributes and <script> elements are never run",
		"nothing is fetched: url() is dropped unless it is a data:image, and so is <link>",
		"position absolute, fixed and sticky, float, z-index, inset, top, left: the element stays in the flow",
		"at-rules (@media, @keyframes, @import, @font-face, @supports) are skipped; no transitions or animations",
		"pseudo-elements (::before, ::after) and CSS generated content",
		":focus, :active and :visited never match; :hover styles the component that says it",
		"calc(), min(), max() and clamp() are not computed",
		"canvas, video, audio, iframe, object and embed show their name only",
		"a terminal client shows text colour, background, bold, italic, underline, alignment, borders and layout; it ignores sizes of letters, fonts, shadows, radius and opacity",
	}
}

func stripComments(s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "/*")
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteByte(' ')
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			return b.String()
		}
		s = s[i+2+j+2:]
	}
}

// parseDecls reads "a: b; c: d !important", shorthands expanded.
func parseDecls(text string, out []decl, note func(string, ...any)) []decl {
	for _, one := range splitList(text, ';') {
		name, val, ok := strings.Cut(one, ":")
		if !ok {
			continue
		}
		name, val = strings.TrimSpace(name), strings.TrimSpace(val)
		if !strings.HasPrefix(name, "--") {
			name = strings.ToLower(name)
		}
		important := false
		if i := strings.LastIndexByte(val, '!'); i >= 0 && strings.EqualFold(strings.TrimSpace(val[i+1:]), "important") {
			val, important = strings.TrimSpace(val[:i]), true
		}
		if name == "" || val == "" || len(val) > maxValue || len(name) > maxName {
			continue
		}
		if len(out) >= maxDecls {
			note("css: more than %d declarations", maxDecls)
			return out
		}
		add := func(n, v string) { out = append(out, decl{n, v, important}) }
		if strings.HasPrefix(name, "--") {
			add(name, val)
			continue
		}
		expand(name, val, add, note)
	}
	return out
}

func sides(val string) (t, r, b, l string) {
	f := splitValue(val)
	switch len(f) {
	case 0:
		return
	case 1:
		return f[0], f[0], f[0], f[0]
	case 2:
		return f[0], f[1], f[0], f[1]
	case 3:
		return f[0], f[1], f[2], f[1]
	}
	return f[0], f[1], f[2], f[3]
}

// splitValue splits at spaces outside brackets and quotes.
func splitValue(s string) []string {
	var out []string
	for _, w := range splitList(strings.Join(strings.Fields(s), " "), ' ') {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

func isBorderStyle(s string) bool {
	switch s {
	case "solid", "dashed", "dotted", "double", "none", "hidden", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func looksLength(s string) bool {
	s = strings.ToLower(s)
	for _, u := range []string{"px", "pt", "em", "rem", "%", "ch"} {
		s = strings.TrimSuffix(s, u)
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func expand(name, val string, add func(n, v string), note func(string, ...any)) {
	lower := strings.ToLower(val)
	switch name {
	case "padding", "margin":
		t, r, b, l := sides(val)
		if strings.Contains(lower, "var(") && len(splitValue(val)) == 1 {
			t, r, b, l = val, val, val, val
		}
		add(name+"-top", t)
		add(name+"-right", r)
		add(name+"-bottom", b)
		add(name+"-left", l)
	case "gap", "grid-gap":
		f := splitValue(val)
		if len(f) == 0 {
			return
		}
		add("row-gap", f[0])
		add("column-gap", f[len(f)-1])
	case "background":
		if strings.Contains(lower, "gradient(") || strings.HasPrefix(lower, "url(") {
			add("background-image", val)
			return
		}
		add("background-color", val)
	case "border":
		if lower == "none" || lower == "0" {
			add("border-width", "0")
			add("border-style", "none")
			return
		}
		for _, w := range splitValue(val) {
			switch lw := strings.ToLower(w); {
			case isBorderStyle(lw):
				add("border-style", lw)
			case looksLength(lw):
				add("border-width", lw)
			default:
				add("border-color", w)
			}
		}
	case "flex":
		grow, shrink, basis := "1", "1", "0%"
		switch lower {
		case "none":
			grow, shrink, basis = "0", "0", "auto"
		case "auto":
			basis = "auto"
		case "initial":
			grow, basis = "0", "auto"
		default:
			numbers := 0
			for _, w := range splitValue(val) {
				if _, err := strconv.ParseFloat(w, 64); err == nil && numbers < 2 {
					if numbers == 0 {
						grow = w
					} else {
						shrink = w
					}
					numbers++
					continue
				}
				basis = w
			}
			if numbers == 0 {
				grow = "1"
			}
		}
		add("flex-grow", grow)
		add("flex-shrink", shrink)
		add("flex-basis", basis)
	case "flex-flow":
		for _, w := range splitValue(lower) {
			if strings.HasPrefix(w, "wrap") || w == "nowrap" {
				add("flex-wrap", w)
			} else {
				add("flex-direction", w)
			}
		}
	case "font":
		f := splitValue(val)
		for i, w := range f {
			lw := strings.ToLower(w)
			size, height, _ := strings.Cut(lw, "/")
			switch {
			case lw == "bold" || lw == "bolder" || len(lw) == 3 && strings.HasSuffix(lw, "00"):
				add("font-weight", lw)
			case lw == "italic" || lw == "oblique":
				add("font-style", lw)
			case looksLength(size):
				add("font-size", size)
				if height != "" {
					add("line-height", height)
				}
				if i+1 < len(f) {
					add("font-family", strings.Join(f[i+1:], " "))
				}
				return
			}
		}
	default:
		if !slices.Contains(layoutProps, name) && !slices.Contains(paintProps, name) {
			note("css property: %s", name)
			return
		}
		add(name, val)
	}
}

func (s *stylesheet) add(r *rule) {
	c := r.sel.parts[len(r.sel.parts)-1]
	key := "*"
	switch {
	case c.id != "":
		key = "#" + c.id
	case len(c.classes) > 0:
		key = "." + c.classes[0]
	case c.tag != "":
		key = c.tag
	}
	s.byKey[key] = append(s.byKey[key], r)
}

// parseSheet reads style sheets. :root rules' custom properties are inherited like any other.
func parseSheet(css string, note func(string, ...any)) *stylesheet {
	s := &stylesheet{byKey: map[string][]*rule{}}
	css = stripComments(css)
	rules, decls := 0, 0
	i := 0
	// block gives the end of the block opened just before from
	block := func(from int) int {
		level := 1
		for j := from; j < len(css); j++ {
			switch css[j] {
			case '{':
				level++
			case '}':
				if level--; level == 0 {
					return j
				}
			case '"', '\'':
				q := css[j]
				for j++; j < len(css) && css[j] != q; j++ {
					if css[j] == '\\' {
						j++
					}
				}
			}
		}
		return len(css)
	}
	for i < len(css) {
		open := strings.IndexByte(css[i:], '{')
		semi := strings.IndexByte(css[i:], ';')
		head := strings.TrimSpace(css[i:])
		if strings.HasPrefix(head, "@") && semi >= 0 && (open < 0 || semi < open) {
			note("css at-rule: %s", splitValue(head)[0])
			i += semi + 1
			continue
		}
		if open < 0 {
			break
		}
		open += i
		prelude := strings.TrimSpace(css[i:open])
		end := block(open + 1)
		body := css[open+1 : min(end, len(css))]
		i = min(end+1, len(css))
		if strings.HasPrefix(prelude, "@") {
			note("css at-rule: %s", splitValue(prelude)[0])
			continue
		}
		if rules >= maxRules || decls >= maxDecls {
			note("css: more than %d rules or %d declarations", maxRules, maxDecls)
			break
		}
		ds := parseDecls(body, nil, note)
		decls += len(ds)
		if len(ds) == 0 {
			continue
		}
		for _, one := range splitList(prelude, ',') {
			sel, err := parseSelectors(one)
			if err != nil {
				note("css selector: %s", strings.TrimSpace(one))
				continue
			}
			rules++
			s.add(&rule{sel: sel[0], decls: ds, order: rules})
		}
	}
	return s
}

// style is one element's computed style: property to value, var() resolved.
type style map[string]string

type applied struct {
	spec, order int
	d           decl
}

// cascade computes n's style from its parent's. hover also applies the element's own :hover rules.
func (s *stylesheet) cascade(n *node, parent style, hover bool, note func(string, ...any)) style {
	var found []applied
	take := func(key string) {
		for _, r := range s.byKey[key] {
			if r.sel.match(n, hover) {
				for i, d := range r.decls {
					found = append(found, applied{r.sel.spec, r.order*1000 + min(i, 999), d})
				}
			}
		}
	}
	take("*")
	take(n.tag)
	if id := n.get("id"); id != "" {
		take("#" + id)
	}
	cs := classes(n)
	for i, c := range cs {
		if !slices.Contains(cs[:i], c) {
			take("." + c)
		}
	}
	ua := userAgent[n.tag]
	slices.SortStableFunc(found, func(a, b applied) int {
		if a.spec != b.spec {
			return a.spec - b.spec
		}
		return a.order - b.order
	})
	out := style{}
	for _, name := range inherited {
		if v, ok := parent[name]; ok {
			out[name] = v
		}
	}
	for k, v := range parent {
		if strings.HasPrefix(k, "--") {
			out[k] = v
		}
	}
	own := style{}
	for _, d := range ua {
		own[d.name] = d.val
	}
	var inline []decl
	if a, ok := n.attr("style"); ok {
		inline = parseDecls(a, nil, note)
	}
	for _, important := range []bool{false, true} {
		for _, a := range found {
			if a.d.important == important {
				own[a.d.name] = a.d.val
			}
		}
		for _, d := range inline {
			if d.important == important {
				own[d.name] = d.val
			}
		}
	}
	for k, v := range own {
		if strings.HasPrefix(k, "--") {
			out[k] = v
		}
	}
	for k, v := range own {
		if strings.HasPrefix(k, "--") {
			continue
		}
		if strings.Contains(v, "var(") {
			var ok bool
			if v, ok = resolve(v, out, 0); !ok {
				continue
			}
			// a shorthand written as one var() is expanded now that it is known
		}
		switch strings.ToLower(v) {
		case "inherit":
			if pv, ok := parent[k]; ok {
				out[k] = pv
			}
			continue
		case "initial", "unset", "revert":
			delete(out, k)
			continue
		}
		out[k] = v
	}
	// font sizes are relative to the parent's: kept in px
	if v, ok := own["font-size"]; ok {
		if r, ok := resolve(v, out, 0); ok {
			if px, ok := fontPx(r, fontOf(parent)); ok {
				out["font-size"] = strconv.FormatFloat(px, 'f', -1, 64) + "px"
			}
		}
	}
	return out
}

// resolve puts custom properties into v; false when one is missing and has no fallback.
func resolve(v string, vars style, level int) (string, bool) {
	for {
		i := strings.Index(v, "var(")
		if i < 0 {
			return v, true
		}
		if level >= maxVarDepth || len(v) > maxValue {
			return "", false
		}
		open, end := 1, -1
		for j := i + 4; j < len(v); j++ {
			if v[j] == '(' {
				open++
			} else if v[j] == ')' {
				if open--; open == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			return "", false
		}
		parts := splitList(v[i+4:end], ',')
		got, ok := vars[strings.TrimSpace(parts[0])]
		if !ok {
			if len(parts) < 2 {
				return "", false
			}
			got = strings.TrimSpace(strings.Join(parts[1:], ","))
		}
		got, ok = resolve(got, vars, level+1)
		if !ok || len(got)+len(v) > maxValue {
			return "", false
		}
		v = v[:i] + got + v[end+1:]
		level++
	}
}

func fontOf(s style) float64 {
	if px, ok := fontPx(s["font-size"], 16); ok {
		return px
	}
	return 16
}

func fontPx(v string, parent float64) (float64, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "":
		return 0, false
	case "xx-small":
		return 9, true
	case "x-small":
		return 10, true
	case "small":
		return 13, true
	case "medium":
		return 16, true
	case "large":
		return 18, true
	case "x-large":
		return 24, true
	case "xx-large":
		return 32, true
	case "smaller":
		return parent / 1.2, true
	case "larger":
		return parent * 1.2, true
	}
	for _, u := range []struct {
		suffix string
		k      float64
	}{{"rem", 16}, {"em", parent}, {"px", 1}, {"pt", 4.0 / 3}, {"%", parent / 100}} {
		if s, ok := strings.CutSuffix(v, u.suffix); ok {
			f, err := strconv.ParseFloat(s, 64)
			return min(max(f*u.k, 0), 500), err == nil && f == f
		}
	}
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil && f >= 0 && f <= 500
}

// userAgent is the little of a browser's own style sheet that components need.
var userAgent = func() map[string][]decl {
	m := map[string][]decl{}
	set := func(css string, tags ...string) {
		for _, t := range tags {
			m[t] = parseDecls(css, m[t], func(string, ...any) {})
		}
	}
	set("display: none", "head", "meta", "title", "script", "style", "link", "template", "base", "noscript", "option")
	set("font-weight: bold", "b", "strong", "th", "h1", "h2", "h3", "h4", "h5", "h6")
	set("font-style: italic", "i", "em", "cite", "dfn", "var", "address")
	set("text-decoration: underline", "u", "ins")
	set("text-decoration: line-through", "s", "strike", "del")
	set("font-family: monospace", "code", "kbd", "samp", "tt", "pre")
	set("white-space: pre", "pre")
	set("font-size: smaller", "small", "sub", "sup")
	set("background-color: #ffff00; color: #000000", "mark")
	set("text-align: center", "center")
	set("font-size: 2em", "h1")
	set("font-size: 1.5em", "h2")
	set("font-size: 1.17em", "h3")
	set("font-size: 0.83em", "h5")
	set("font-size: 0.67em", "h6")
	set("list-style-type: disc", "ul")
	set("list-style-type: decimal", "ol")
	return m
}()

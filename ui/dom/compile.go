// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
)

// MaxComponents is the most components a document compiles to (a tree holds no more).
const MaxComponents = 5000

type compiler struct {
	d      *Doc
	styles map[*node]style
	marked map[*node]bool
	ids    map[*node]ui.NodeID
	labels map[string]*node // label[for]
	count  int
	err    error
}

var inlineTags = map[string]bool{"span": true, "b": true, "i": true, "em": true, "strong": true, "u": true, "s": true, "small": true,
	"big": true, "code": true, "kbd": true, "samp": true, "tt": true, "sub": true, "sup": true, "a": true, "font": true, "label": true,
	"abbr": true, "mark": true, "cite": true, "dfn": true, "var": true, "q": true, "time": true, "br": true, "ins": true, "del": true,
	"strike": true, "wbr": true, "data": true, "output": true, "nobr": true}

var blockTags = map[string]bool{"body": true, "div": true, "p": true, "section": true, "article": true, "header": true, "footer": true,
	"main": true, "nav": true, "aside": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "ul": true,
	"ol": true, "li": true, "table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true, "td": true, "th": true,
	"form": true, "fieldset": true, "legend": true, "pre": true, "blockquote": true, "figure": true, "figcaption": true, "dl": true,
	"dt": true, "dd": true, "details": true, "summary": true, "address": true, "center": true, "menu": true, "dialog": true,
	"hr": true, "caption": true}

// elements that are a component of their own
var controlTags = map[string]bool{"input": true, "select": true, "textarea": true, "button": true, "img": true, "svg": true,
	"progress": true, "meter": true, "canvas": true, "video": true, "audio": true, "iframe": true, "object": true, "embed": true, "hr": true}

func (c *compiler) style(n *node) style {
	if s, ok := c.styles[n]; ok {
		return s
	}
	var parent style
	if n.parent != nil {
		parent = c.style(n.parent)
	}
	s := c.d.stylesheet().cascade(n, parent, false, c.d.note)
	c.styles[n] = s
	return s
}

func (d *Doc) stylesheet() *stylesheet {
	if d.sheet != nil && d.sheetAt == d.version {
		return d.sheet
	}
	var b strings.Builder
	b.WriteString(d.extraCSS)
	elements(d.body, func(n *node) bool {
		if n.tag == "style" && b.Len() < 2*MaxMarkup {
			b.WriteByte('\n')
			b.WriteString(textOf(n))
		}
		return true
	})
	s := parseSheet(b.String(), d.note)
	// the variables the page was given are the body's, which a sheet may override
	var vars []decl
	for k, v := range d.vars {
		vars = append(vars, decl{name: k, val: v})
	}
	if len(vars) > 0 {
		s.byKey["body"] = append([]*rule{{sel: selector{parts: []compound{{tag: "body"}}, combs: []byte{0}, spec: -1}, decls: vars}}, s.byKey["body"]...)
	}
	d.sheet, d.sheetAt = s, d.version
	return s
}

// displayOf is the element's display, by its style or its tag.
func (c *compiler) displayOf(n *node) string {
	if v := strings.ToLower(c.style(n)["display"]); v != "" {
		return v
	}
	switch {
	case blockTags[n.tag]:
		return "block"
	case n.tag == "button" || n.tag == "input" || n.tag == "select" || n.tag == "textarea" || n.tag == "img" || n.tag == "progress" || n.tag == "meter":
		return "inline-block"
	}
	return "inline"
}

func (c *compiler) hidden(n *node) bool {
	if n.tag == textTag {
		return false
	}
	if _, ok := n.attr("hidden"); ok {
		return true
	}
	st := c.style(n)
	switch {
	case c.displayOf(n) == "none":
		return true
	case st["visibility"] == "hidden" || st["visibility"] == "collapse":
		c.d.note("css: visibility hidden removes the element (its room is not kept)")
		return true
	case n.tag == "input" && strings.EqualFold(n.get("type"), "hidden"):
		return true
	case n.tag == "label" && c.checkFor(n) != nil:
		return true // its words are the box's
	}
	return false
}

func checkable(n *node) bool {
	t := strings.ToLower(n.get("type"))
	return n.tag == "input" && (t == "checkbox" || t == "radio")
}

func (c *compiler) checkFor(label *node) *node {
	id := label.get("for")
	if id == "" {
		return nil
	}
	if n := c.labels["\x00"+id]; n != nil {
		return n
	}
	return nil
}

func interactive(n *node, st style) bool {
	if n.tag == "button" || n.tag == "summary" || n.tag == "a" && n.get("href") != "" || strings.EqualFold(st["cursor"], "pointer") {
		return true
	}
	switch strings.ToLower(n.get("role")) {
	case "button", "link", "tab", "menuitem", "option":
		return true
	}
	for _, a := range n.attrs {
		if a.name == "onclick" || a.name == "tabindex" || strings.HasPrefix(a.name, "data-") {
			return true
		}
	}
	return false
}

// prepare finds the labels, the ids and what takes a click.
func (c *compiler) prepare() {
	d := c.d
	byID := map[string][]*node{}
	var walk func(n *node, delegated bool)
	walk = func(n *node, delegated bool) {
		for _, a := range n.attrs {
			if strings.HasPrefix(a.name, "on") {
				d.note("attribute %s is not run (use addEventListener)", a.name)
			}
		}
		if n.tag == "script" {
			d.note("element: script is not run")
		}
		if n.tag == "link" {
			d.note("element: link is not fetched")
		}
		if id := n.get("id"); id != "" {
			byID[id] = append(byID[id], n)
		}
		own := n.listen["click"]
		if own || delegated && interactive(n, c.style(n)) {
			c.marked[n] = true
		}
		for _, k := range n.kids {
			if k.tag != textTag {
				walk(k, delegated || own)
			}
		}
	}
	walk(d.body, d.listen["click"])
	for id, list := range byID {
		if checkable(list[0]) {
			c.labels["\x00"+id] = list[0]
		}
		if len(list) == 1 && usableID(id) {
			c.ids[list[0]] = ui.NodeID(id)
		}
	}
	elements(d.body, func(n *node) bool {
		if n.tag == "label" && n.get("for") != "" {
			c.labels[n.get("for")] = n
		}
		return true
	})
}

func usableID(s string) bool {
	if len(s) > 64 || s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isNameByte(s[i]) {
			return false
		}
	}
	// the names Compile makes itself
	if (s[0] == 'd' || s[0] == 't') && len(s) > 1 && s[1] >= '0' && s[1] <= '9' {
		return false
	}
	return true
}

func (c *compiler) id(n *node) ui.NodeID {
	if id, ok := c.ids[n]; ok {
		return id
	}
	return ui.NodeID("d" + strconv.Itoa(n.id))
}

func (c *compiler) make(id ui.NodeID, widget string) *ui.Node {
	if c.count++; c.count > MaxComponents && c.err == nil {
		c.err = fmt.Errorf("the document makes more than %d components", MaxComponents)
	}
	return &ui.Node{ID: id, Widget: widget, Props: map[string]ui.Value{}}
}

// action names the script's dispatcher for events of n.
func (c *compiler) action(u *ui.Node, ev string, n *node) {
	if c.d.callback == "" {
		return
	}
	if u.On == nil {
		u.On = map[string]ui.Action{}
	}
	u.On[ev] = ui.Action{Callback: c.d.callback, Args: map[string]ui.Value{"doc": float64(c.d.docKey), "node": float64(n.id)}}
}

// Compile turns the document into a component tree. callback is the id of the script's event
// dispatcher ("" for none). It is remembered for Changes.
func (d *Doc) Compile(callback string) (*ui.Node, error) {
	d.callback = callback
	root, err := d.build()
	if err != nil {
		return nil, err
	}
	d.last, d.lastAt = root, d.version
	return root.Clone(), nil
}

func (d *Doc) build() (*ui.Node, error) {
	c := &compiler{d: d, styles: map[*node]style{}, marked: map[*node]bool{}, ids: map[*node]ui.NodeID{}, labels: map[string]*node{}}
	c.prepare()
	root := c.make(c.id(d.body), "col")
	if !c.hidden(d.body) {
		st := c.style(d.body)
		kids, dir := c.contents(d.body, st)
		c.arrange(root, d.body, st, dir)
		root.Children = kids
		c.finishContainer(root, d.body, st)
		if c.marked[d.body] {
			c.action(root, "click", d.body)
		}
	}
	if c.err != nil {
		return nil, c.err
	}
	prune(root)
	if err := ui.Validate(root); err != nil {
		return nil, err
	}
	return root, nil
}

func prune(n *ui.Node) {
	if len(n.Props) == 0 {
		n.Props = nil
	}
	for _, k := range n.Children {
		prune(k)
	}
}

// runnable reports whether n can be words within its parent's line.
func (c *compiler) runnable(n *node) bool {
	if n.tag == textTag {
		return true
	}
	if c.hidden(n) {
		return true
	}
	if n.tag == "br" {
		return true
	}
	if controlTags[n.tag] || c.marked[n] || c.displayOf(n) != "inline" || n.follow {
		return false
	}
	st := c.style(n)
	for _, k := range []string{"width", "height", "flex-grow", "border-style", "padding-top", "padding-left", "padding-bottom", "padding-right"} {
		if v := st[k]; v != "" && v != "0" && v != "0px" && v != "none" {
			if strings.HasPrefix(k, "border") || inlineTags[n.tag] || len(n.kids) == 0 {
				return false
			}
		}
	}
	for _, k := range n.kids {
		if !c.runnable(k) {
			return false
		}
	}
	return true
}

func (c *compiler) textual(n *node, st style) bool {
	flex := strings.Contains(c.displayOf(n), "flex") || strings.Contains(c.displayOf(n), "grid")
	for _, k := range n.kids {
		if k.tag == textTag || c.hidden(k) {
			continue
		}
		if flex || !c.runnable(k) {
			return false
		}
	}
	return true
}

type run struct {
	t            string
	fg, bg, font string
	b, i, u, s   bool
	size         float64
	link         string
}

type words struct {
	lines [][]run
	open  bool // the last line ends in text a space would separate
}

func (w *words) newline() { w.lines, w.open = append(w.lines, nil), false }

func (w *words) add(r run, pre bool) {
	if len(w.lines) == 0 {
		w.newline()
	}
	if pre {
		for i, part := range strings.Split(strings.ReplaceAll(r.t, "\t", "    "), "\n") {
			if i > 0 {
				w.newline()
			}
			if part != "" {
				p := r
				p.t = part
				w.lines[len(w.lines)-1] = append(w.lines[len(w.lines)-1], p)
				w.open = true
			}
		}
		return
	}
	f := strings.Fields(r.t)
	t := strings.Join(f, " ")
	lead := r.t != "" && strings.TrimLeft(r.t, " \t\r\n\f") != r.t
	trail := r.t != "" && strings.TrimRight(r.t, " \t\r\n\f") != r.t
	last := len(w.lines) - 1
	if lead && w.open {
		t = " " + t
	}
	if trail && t != "" && t != " " {
		t += " "
	}
	if t == "" {
		return
	}
	if strings.HasSuffix(t, " ") {
		w.open = false
	} else {
		w.open = true
	}
	r.t = t
	if k := len(w.lines[last]); k > 0 {
		p := &w.lines[last][k-1]
		q := r
		q.t = p.t
		if *p == q {
			p.t += t
			return
		}
	}
	w.lines[last] = append(w.lines[last], r)
}

func (w *words) trim() {
	for i := range w.lines {
		l := w.lines[i]
		for len(l) > 0 {
			l[len(l)-1].t = strings.TrimRight(l[len(l)-1].t, " ")
			if l[len(l)-1].t != "" {
				break
			}
			l = l[:len(l)-1]
		}
		w.lines[i] = l
	}
	for len(w.lines) > 0 && len(w.lines[len(w.lines)-1]) == 0 {
		w.lines = w.lines[:len(w.lines)-1]
	}
}

func transform(t, how string) string {
	switch how {
	case "uppercase":
		return strings.ToUpper(t)
	case "lowercase":
		return strings.ToLower(t)
	case "capitalize":
		f := strings.Split(t, " ")
		for i, w := range f {
			if w != "" {
				r := []rune(w)
				f[i] = strings.ToUpper(string(r[0])) + string(r[1:])
			}
		}
		return strings.Join(f, " ")
	}
	return t
}

func bold(v string) bool {
	n, err := strconv.ParseFloat(v, 64)
	return v == "bold" || v == "bolder" || err == nil && n >= 600
}

// collect adds n's words; base is the block that shows them.
func (c *compiler) collect(w *words, n *node, base style, deco run) {
	if n.tag == textTag {
		st := c.style(n.parent)
		r := deco
		r.t = transform(n.text, st["text-transform"])
		if col, ok := colour(st["color"]); ok && st["color"] != base["color"] {
			r.fg = col
		}
		r.b = bold(st["font-weight"]) && !bold(base["font-weight"])
		r.i = st["font-style"] == "italic" && base["font-style"] != "italic"
		if st["font-size"] != base["font-size"] {
			r.size = math.Round(fontOf(st)*0.75*100) / 100
		}
		if f := st["font-family"]; f != base["font-family"] {
			r.font = cleanFont(f)
		}
		pre := strings.HasPrefix(st["white-space"], "pre")
		w.add(r, pre)
		return
	}
	if c.hidden(n) {
		return
	}
	if n.tag == "br" {
		if len(w.lines) == 0 {
			w.newline()
		}
		w.newline()
		return
	}
	st := c.style(n)
	d := deco
	if st["background-color"] != "" {
		if col, ok := colour(st["background-color"]); ok {
			d.bg = col
		}
	}
	if t := st["text-decoration"]; t != "" {
		d.u = d.u || strings.Contains(t, "underline")
		d.s = d.s || strings.Contains(t, "line-through")
	}
	if n.tag == "a" {
		if h := n.get("href"); webLink(h) {
			d.link, d.u = h, true
		}
	}
	margin := func(side string) {
		if px, ok := pixels(st["margin-"+side], fontOf(st)); ok && px > 0 {
			w.add(run{t: " "}, false)
		}
	}
	margin("left")
	for _, k := range n.kids {
		c.collect(w, k, base, d)
	}
	margin("right")
}

func webLink(h string) bool {
	l := strings.ToLower(h)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:")
}

// label makes a label of the words of nodes, shown in base's style. nil for no words.
func (c *compiler) label(id ui.NodeID, nodes []*node, base style, prefix string) *ui.Node {
	w := &words{}
	if prefix != "" {
		w.add(run{t: prefix}, false)
	}
	deco := run{}
	if t := base["text-decoration"]; t != "" {
		deco.s = strings.Contains(t, "line-through")
	}
	for _, n := range nodes {
		c.collect(w, n, base, deco)
	}
	w.trim()
	if len(w.lines) == 0 || len(w.lines) == 1 && len(w.lines[0]) == 1 && w.lines[0][0].t == strings.TrimSpace(prefix) && prefix != "" {
		return nil
	}
	u := c.make(id, "label")
	var text []string
	styled := len(w.lines) > 1
	var lines []ui.Value
	for _, l := range w.lines {
		var plain strings.Builder
		rs := []ui.Value{}
		for _, r := range l {
			plain.WriteString(r.t)
			m := map[string]ui.Value{"t": r.t}
			for k, v := range map[string]string{"fg": r.fg, "bg": r.bg, "font": r.font, "link": r.link} {
				if v != "" {
					m[k], styled = v, true
				}
			}
			for k, v := range map[string]bool{"b": r.b, "i": r.i, "u": r.u, "s": r.s} {
				if v {
					m[k], styled = true, true
				}
			}
			if r.size > 0 {
				m["size"], styled = r.size, true
			}
			rs = append(rs, m)
		}
		if len(rs) == 0 {
			rs = append(rs, map[string]ui.Value{"t": ""}) // a blank line
		}
		text = append(text, plain.String())
		lines = append(lines, rs)
	}
	u.Props["text"] = strings.Join(text, "\n")
	if styled {
		u.Props["runs"] = lines
	}
	if a := base["text-align"]; a == "center" || a == "right" {
		u.Props["align"] = a
	}
	return u
}

// contents compiles n's children and says which way they run.
func (c *compiler) contents(n *node, st style) (out []*ui.Node, dir string) {
	display := c.displayOf(n)
	flex, grid := strings.Contains(display, "flex"), strings.Contains(display, "grid")
	dir = "col"
	switch {
	case grid:
		dir = "grid"
	case flex && !strings.HasPrefix(st["flex-direction"], "column"):
		dir = "row"
	case !flex && n.tag == "tr":
		dir = "row"
	}
	var group []*node
	flush := func() {
		if len(group) == 0 {
			return
		}
		if u := c.label(ui.NodeID("t"+strconv.Itoa(group[0].id)), group, st, ""); u != nil {
			if v := paint(textPaint(st), nil); v != nil {
				u.Props["style"] = v
			}
			out = append(out, u)
		}
		group = nil
	}
	for _, k := range n.kids {
		switch {
		case k.tag == textTag:
			if flex || grid {
				if strings.TrimSpace(k.text) != "" {
					group = append(group, k)
					flush()
				}
				continue
			}
			group = append(group, k)
		case c.hidden(k):
		case !flex && !grid && c.runnable(k):
			group = append(group, k)
		default:
			flush()
			if u := c.element(k, st, dir); u != nil {
				if i, ok := pinned(c.style(k)); ok {
					c.d.note("css: position %s is shown in the flow", i)
				}
				out = append(out, u)
			}
		}
		if c.err != nil {
			return nil, dir
		}
	}
	flush()
	if strings.HasSuffix(st["flex-direction"], "-reverse") && flex {
		slices.Reverse(out)
	}
	return out, dir
}

func pinned(st style) (string, bool) {
	switch p := st["position"]; p {
	case "absolute", "fixed", "sticky":
		return p, true
	}
	return "", false
}

// textPaint is the part of a style that words take from the box they are in.
func textPaint(st style) style {
	out := style{}
	for _, k := range []string{"color", "font-weight", "font-style", "font-family", "font-size", "text-align", "text-decoration", "letter-spacing", "white-space", "text-shadow"} {
		if v, ok := st[k]; ok {
			out[k] = v
		}
	}
	return out
}

// inlineRow reports a block whose boxes are all inline ones (buttons side by side).
func (c *compiler) inlineRow(n *node) bool {
	boxes := 0
	for _, k := range n.kids {
		if k.tag == textTag || c.hidden(k) {
			continue
		}
		if !strings.HasPrefix(c.displayOf(k), "inline") || k.tag == "br" {
			return false
		}
		if !c.runnable(k) {
			boxes++
		}
	}
	return boxes > 0
}

// arrange sets how u places its children.
func (c *compiler) arrange(u *ui.Node, n *node, st style, dir string) {
	l := &u.Layout
	font := fontOf(st)
	display := c.displayOf(n)
	flex, grid := strings.Contains(display, "flex"), strings.Contains(display, "grid")
	gap := func(k string) string { return c.length(st[k], font) }
	if !flex && !grid && n.tag != "tr" && c.inlineRow(n) {
		dir, l.Wrap, l.Gap = "row", true, "4px"
	}
	l.Dir = dir
	switch dir {
	case "row":
		if g := gap("column-gap"); g != "" {
			l.Gap = g
		}
	case "grid":
		l.Cols = tracks(st["grid-template-columns"])
		l.Gap = gap("column-gap")
	default:
		l.Gap = gap("row-gap")
	}
	if l.Gap == "" {
		l.Gap = "0px"
	}
	if flex {
		l.Wrap = strings.HasPrefix(st["flex-wrap"], "wrap")
	}
	if flex || grid {
		switch v := st["justify-content"]; v {
		case "flex-start", "start", "left", "":
		case "flex-end", "end", "right":
			l.Justify = "end"
		case "center", "space-between", "space-around", "space-evenly":
			l.Justify = v
		default:
			c.d.note("css: justify-content: %s", v)
		}
		l.Align = alignWord(st["align-items"])
	}
}

func alignWord(v string) string {
	switch v {
	case "flex-start", "start":
		return "start"
	case "flex-end", "end":
		return "end"
	case "center", "baseline", "stretch":
		return v
	}
	return ""
}

func tracks(v string) int {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if rest, ok := strings.CutPrefix(v, "repeat("); ok {
		n, _, _ := strings.Cut(rest, ",")
		if k, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && k > 0 {
			return min(k, 64)
		}
	}
	return min(len(splitValue(v)), 64)
}

// length is a CSS length as a layout takes it ("" when there is none).
func (c *compiler) length(v string, font float64) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "", "auto", "none", "fit-content", "max-content", "min-content", "inherit", "normal":
		return ""
	}
	num := func(f float64) string { return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64) }
	for _, u := range []struct {
		suffix, out string
		k           float64
	}{{"rem", "px", 16}, {"em", "px", font}, {"px", "px", 1}, {"pt", "px", 4.0 / 3}, {"%", "%", 1}, {"ch", "c", 1}} {
		if s, ok := strings.CutSuffix(v, u.suffix); ok {
			if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 0 && f < 100000 {
				return num(f*u.k) + u.out
			}
			break
		}
	}
	if v == "0" {
		return "0px"
	}
	c.d.note("css length: %s", v)
	return ""
}

func pixels(v string, font float64) (float64, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, u := range []struct {
		suffix string
		k      float64
	}{{"rem", 16}, {"em", font}, {"px", 1}, {"pt", 4.0 / 3}} {
		if s, ok := strings.CutSuffix(v, u.suffix); ok {
			f, err := strconv.ParseFloat(s, 64)
			return f * u.k, err == nil
		}
	}
	return 0, false
}

func percent(v string) (float64, bool) {
	s, ok := strings.CutSuffix(strings.TrimSpace(v), "%")
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// place sets where u, made from n, sits in its parent.
func (c *compiler) place(u *ui.Node, n *node, st, parent style, dir string) {
	l := &u.Layout
	font := fontOf(st)
	l.W, l.H = c.length(st["width"], font), c.length(st["height"], font)
	l.MinW, l.MinH = c.length(st["min-width"], font), c.length(st["min-height"], font)
	l.MaxW, l.MaxH = c.length(st["max-width"], font), c.length(st["max-height"], font)
	number := func(k string) (float64, bool) {
		f, err := strconv.ParseFloat(st[k], 64)
		return f, err == nil && f >= 0 && f < 100000
	}
	if f, ok := number("flex-grow"); ok {
		l.Grow = f
	}
	if f, ok := number("flex-shrink"); ok && f != 1 {
		l.Shrink = &f
	}
	if b := st["flex-basis"]; b == "0%" {
		l.Basis = "0px"
	} else {
		l.Basis = c.length(b, font)
	}
	l.AlignSelf = alignWord(st["align-self"])
	if f, err := strconv.Atoi(st["order"]); err == nil {
		l.Order = f
	}
	// the cells of a table's row share it
	if (n.tag == "td" || n.tag == "th") && dir == "row" && l.Grow == 0 && l.W == "" {
		l.Grow, l.Basis = 1, "0px"
	}
}

// finishContainer adds what every element's component takes from it.
func (c *compiler) finishContainer(u *ui.Node, n *node, st style) {
	var hover style
	if c.d.stylesheet() != nil && n.parent != nil {
		h := c.d.stylesheet().cascade(n, c.style(n.parent), true, c.d.note)
		hover = style{}
		for k, v := range h {
			if st[k] != v {
				hover[k] = v
			}
		}
	}
	if v := paint(st, hover); v != nil {
		u.Props["style"] = v
	}
	if t := n.get("title"); t != "" {
		u.Props["tip"] = t
	}
	switch v := strings.ToLower(n.get("aria-live")); v {
	case "polite", "assertive", "off":
		u.Props["live"] = v
	}
	// padding is the graphical client's from the style; a terminal takes it from the layout
	if u.Layout.Dir != "" {
		t := st["padding-top"]
		if t != "" && t == st["padding-left"] && t == st["padding-right"] && t == st["padding-bottom"] {
			if px, ok := pixels(t, fontOf(st)); ok && px >= 8 {
				u.Layout.TUI = &ui.Layout{Pad: c.length(t, fontOf(st))}
			}
		}
	}
}

func borderOf(st style) string {
	s := st["border-style"]
	if s == "" || s == "none" || s == "hidden" {
		return ""
	}
	w := 3.0
	if v := st["border-width"]; v != "" {
		if px, ok := pixels(v, 16); ok {
			w = px
		} else if v == "0" {
			w = 0
		}
	}
	switch {
	case w <= 0:
		return ""
	case s == "double":
		return "double"
	case w >= 4:
		return "heavy"
	}
	if r, ok := pixels(st["border-radius"], 16); ok && r > 0 {
		return "rounded"
	}
	return "line"
}

// shows reports whether an empty element is still seen.
func shows(st style) bool {
	return st["background-color"] != "" && st["background-color"] != "transparent" || st["background-image"] != "" ||
		borderOf(st) != "" || st["height"] != "" && st["width"] != ""
}

// bar is a box drawn as a progress bar: an empty child with a percentage width and a background,
// with nothing else in the box but words.
func (c *compiler) bar(n *node, st style) *ui.Node {
	if !(shows(st) || st["height"] != "") {
		return nil
	}
	var fill *node
	var rest []*node
	for _, k := range n.kids {
		if k.tag == textTag {
			rest = append(rest, k)
			continue
		}
		if c.hidden(k) {
			continue
		}
		fs := c.style(k)
		if _, pct := percent(fs["width"]); pct && fill == nil && strings.TrimSpace(textOf(k)) == "" && !slices.ContainsFunc(k.kids, func(x *node) bool { return x.tag != textTag }) &&
			(fs["background-color"] != "" || fs["background-image"] != "") {
			fill = k
			continue
		}
		if controlTags[k.tag] || c.marked[k] || slices.ContainsFunc(k.kids, func(x *node) bool { return x.tag != textTag && !c.runnable(x) }) {
			return nil
		}
		rest = append(rest, k)
	}
	if fill == nil {
		return nil
	}
	fs := c.style(fill)
	pct, _ := percent(fs["width"])
	u := c.make(c.id(n), "gauge")
	u.Props["value"] = max(0, min(pct, 100))
	u.Props["max"] = 100.0
	var text []string
	for _, k := range rest {
		if s := strings.Join(strings.Fields(textOf(k)), " "); s != "" {
			text = append(text, transform(s, st["text-transform"]))
		}
	}
	if len(text) > 0 {
		u.Props["text"] = strings.Join(text, " ")
	} else {
		u.Props["text"] = "{pct}%"
	}
	if col, ok := colour(fs["background-color"]); ok {
		u.Props["fill"] = col
	} else if stops := gradient(fs["background-image"]); len(stops) > 0 {
		u.Props["fill"] = stops[0].Color.Hex()
	}
	return u
}

// element compiles one element that is not words of a line.
func (c *compiler) element(n *node, parent style, dir string) *ui.Node {
	st := c.style(n)
	var u *ui.Node
	clickDone := false
	switch n.tag {
	case "hr":
		u = c.make(c.id(n), "separator")
	case "br":
		return nil
	case "input":
		u = c.input(n)
	case "textarea":
		u = c.make(c.id(n), "input")
		u.Props["value"] = valueOf(n)
		c.field(u, n)
		c.d.note("element: textarea is a one line input")
	case "select":
		u = c.make(c.id(n), "select")
		var options []ui.Value
		elements(n, func(o *node) bool {
			if o.tag == "option" && len(options) < 1000 {
				text := strings.Join(strings.Fields(textOf(o)), " ")
				v, ok := o.attr("value")
				if !ok || v == text {
					options = append(options, text)
				} else {
					options = append(options, map[string]ui.Value{"value": v, "label": text})
				}
			}
			return true
		})
		if len(options) > 0 { // an empty list is left out: Lua cannot hand one back
			u.Props["options"] = options
		}
		u.Props["value"] = valueOf(n)
		c.action(u, "change", n)
	case "img":
		u = c.image(n)
	case "progress", "meter":
		u = c.make(c.id(n), "gauge")
		num := func(k string, def float64) float64 {
			f, err := strconv.ParseFloat(n.get(k), 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				return def
			}
			return f
		}
		lo := num("min", 0)
		u.Props["value"], u.Props["max"] = num("value", 0), num("max", 1)
		if n.tag == "meter" && lo != 0 {
			u.Props["min"] = lo
		}
		text := n.get("aria-label")
		if text == "" {
			text = "{pct}%"
		}
		u.Props["text"] = text
	case "svg":
		u = c.vector(n, st)
	case "canvas", "video", "audio", "iframe", "object", "embed":
		c.d.note("element: %s", n.tag)
		u = c.make(c.id(n), "label")
		u.Props["text"] = "[" + n.tag + " not shown]"
	case "button":
		if c.textual(n, st) || !c.hasBoxes(n) {
			u = c.make(c.id(n), "button")
			l := c.label(c.id(n), n.kids, st, "")
			c.count--
			text := n.get("aria-label")
			if l != nil {
				text, _ = l.Props["text"].(string)
				if r, ok := l.Props["runs"].([]ui.Value); ok && len(r) > 0 {
					u.Props["runs"] = r[0]
				}
			} else if text == "" {
				text = n.get("title")
			}
			u.Props["text"] = text
			if _, off := n.attr("disabled"); off {
				u.Props["enabled"] = false
			}
			c.action(u, "click", n)
			clickDone = true
		}
	}
	if u == nil && !controlTags[n.tag] || u == nil && n.tag == "button" {
		u = c.box(n, st, parent, dir)
	}
	if u == nil {
		return nil
	}
	if _, has := u.Props["style"]; !has {
		c.finishContainer(u, n, st)
	}
	wrapped := u.Layout // what box already arranged
	c.place(u, n, st, parent, dir)
	u.Layout.Dir, u.Layout.Gap, u.Layout.Cols, u.Layout.Wrap = wrapped.Dir, wrapped.Gap, wrapped.Cols, wrapped.Wrap
	u.Layout.Justify, u.Layout.Align = wrapped.Justify, wrapped.Align
	if c.marked[n] && !clickDone {
		spec, _ := ui.Lookup(u.Widget)
		if spec.AcceptsEvent("click") {
			c.action(u, "click", n)
			if u.Widget == "label" && c.d.callback != "" {
				u.Props["click"] = true
			}
		} else {
			w := c.make(u.ID+".w", "col")
			w.Layout, u.Layout = u.Layout, ui.Layout{}
			w.Layout.Dir, w.Layout.Gap = "col", "0px"
			w.Children = []*ui.Node{u}
			c.action(w, "click", n)
			u = w
		}
	}
	return c.scroller(u, n, st)
}

// scroller puts a box that scrolls around u, when the element's style or its script asks.
func (c *compiler) scroller(u *ui.Node, n *node, st style) *ui.Node {
	over := st["overflow-y"]
	if over == "" {
		over = st["overflow"]
	}
	if !n.follow && !strings.Contains(over, "auto") && !strings.Contains(over, "scroll") {
		if strings.HasPrefix(over, "hidden") || over == "clip" {
			u.Layout.Overflow = "clip"
		}
		return u
	}
	s := c.make(u.ID+".s", "scroll")
	if n.follow {
		s.Props["follow"] = true
	}
	s.Layout, u.Layout = u.Layout, ui.Layout{Dir: u.Layout.Dir, Gap: u.Layout.Gap, Cols: u.Layout.Cols, Wrap: u.Layout.Wrap, Justify: u.Layout.Justify, Align: u.Layout.Align, TUI: u.Layout.TUI}
	s.Layout.Dir, s.Layout.Gap, s.Layout.Cols, s.Layout.Wrap, s.Layout.Justify, s.Layout.Align, s.Layout.TUI = "col", "0px", 0, false, "", "", nil
	s.Children = []*ui.Node{u}
	return s
}

func (c *compiler) hasBoxes(n *node) bool {
	for _, k := range n.kids {
		if k.tag != textTag && !c.hidden(k) && !strings.HasPrefix(c.displayOf(k), "inline") {
			return true
		}
	}
	return false
}

func (c *compiler) box(n *node, st, parent style, dir string) *ui.Node {
	prefix := ""
	if n.tag == "li" && st["list-style"] != "none" && st["list-style-type"] != "none" {
		prefix = "• "
		if st["list-style-type"] == "decimal" {
			at, _ := position(n, true)
			prefix = strconv.Itoa(at) + ". "
		}
	}
	if u := c.bar(n, st); u != nil {
		return u
	}
	if c.textual(n, st) {
		u := c.label(c.id(n), n.kids, st, prefix)
		if u == nil {
			if !shows(st) && !c.marked[n] {
				if g, err := strconv.ParseFloat(st["flex-grow"], 64); err == nil && g > 0 {
					return c.make(c.id(n), "spacer")
				}
				return nil
			}
			u = c.make(c.id(n), "label")
			text := ""
			if c.marked[n] {
				if text = n.get("aria-label"); text == "" {
					text = n.get("title")
				}
			}
			u.Props["text"] = text
		}
		return u
	}
	widget := "col"
	kids, d := c.contents(n, st)
	if len(kids) == 0 && !shows(st) && !c.marked[n] {
		return nil
	}
	border := borderOf(st)
	switch {
	case border != "" && n.tag != "tr" && n.tag != "td" && n.tag != "th":
		widget = "box"
	case d == "row":
		widget = "row"
	case d == "grid":
		widget = "grid"
	}
	u := c.make(c.id(n), widget)
	u.Children = kids
	c.arrange(u, n, st, d)
	if widget == "box" {
		u.Props["border"] = border
	} else if u.Layout.Dir == "row" {
		u.Widget = "row"
	}
	if prefix != "" && len(u.Children) > 0 && u.Children[0].Widget == "label" {
		first := u.Children[0]
		if t, ok := first.Props["text"].(string); ok {
			first.Props["text"] = prefix + t
		}
	}
	return u
}

func valueOf(n *node) string {
	switch n.tag {
	case "textarea":
		if v, ok := n.attr("value"); ok {
			return v
		}
		return textOf(n)
	case "select":
		first, chosen := "", ""
		found, any := false, false
		elements(n, func(o *node) bool {
			if o.tag != "option" {
				return true
			}
			v, ok := o.attr("value")
			if !ok {
				v = strings.Join(strings.Fields(textOf(o)), " ")
			}
			if !any {
				first, any = v, true
			}
			if _, sel := o.attr("selected"); sel {
				chosen, found = v, true
			}
			return true
		})
		if found {
			return chosen
		}
		return first
	case "option":
		if v, ok := n.attr("value"); ok {
			return v
		}
		return strings.Join(strings.Fields(textOf(n)), " ")
	case "input":
		if v, ok := n.attr("value"); ok {
			return v
		}
		if checkable(n) {
			return "on"
		}
		return ""
	}
	return n.get("value")
}

func (c *compiler) field(u *ui.Node, n *node) {
	if p := n.get("placeholder"); p != "" {
		u.Props["placeholder"] = p
	}
	c.action(u, "change", n)
	c.action(u, "submit", n)
}

func (c *compiler) input(n *node) *ui.Node {
	kind := strings.ToLower(n.get("type"))
	words := func() string {
		label := c.labels[n.get("id")]
		if label == nil && n.parent != nil && n.parent.tag == "label" {
			label = n.parent
		}
		if label != nil {
			return strings.Join(strings.Fields(textOf(label)), " ")
		}
		for _, k := range []string{"aria-label", "title", "name"} {
			if v := n.get(k); v != "" {
				return v
			}
		}
		return ""
	}
	switch kind {
	case "hidden":
		return nil
	case "checkbox", "radio":
		u := c.make(c.id(n), "toggle")
		_, on := n.attr("checked")
		u.Props["text"], u.Props["value"], u.Props["look"] = words(), on, "check"
		c.action(u, "change", n)
		return u
	case "button", "submit", "reset":
		u := c.make(c.id(n), "button")
		text := n.get("value")
		if text == "" {
			text = map[string]string{"submit": "Submit", "reset": "Reset"}[kind]
		}
		u.Props["text"] = text
		if _, off := n.attr("disabled"); off {
			u.Props["enabled"] = false
		}
		c.action(u, "click", n)
		return u
	case "range":
		u := c.make(c.id(n), "slider")
		num := func(k string, def float64) float64 {
			f, err := strconv.ParseFloat(n.get(k), 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				return def
			}
			return f
		}
		lo, hi := num("min", 0), num("max", 100)
		u.Props["min"], u.Props["max"], u.Props["step"] = lo, hi, num("step", 1)
		u.Props["value"] = num("value", (lo+hi)/2)
		c.action(u, "change", n)
		return u
	case "", "text", "number", "search", "password", "email", "tel", "url":
	default:
		c.d.note("input type: %s is a text input", kind)
	}
	u := c.make(c.id(n), "input")
	u.Props["value"] = valueOf(n)
	if kind == "password" {
		u.Props["secret"] = true
	}
	c.field(u, n)
	return u
}

// picture is an image source that fetches nothing: a data:image or a file of the package.
func picture(src string) bool {
	l := strings.ToLower(src)
	if strings.HasPrefix(l, "data:image/") {
		return true
	}
	return src != "" && !strings.Contains(src, ":") && !strings.Contains(src, "..") && !strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "\\")
}

func (c *compiler) image(n *node) *ui.Node {
	alt := n.get("alt")
	if src := n.get("src"); picture(src) {
		u := c.make(c.id(n), "image")
		u.Props["src"], u.Props["alt"] = src, alt
		return u
	}
	c.d.note("element: img from the network is shown as its description")
	if alt == "" {
		return nil
	}
	u := c.make(c.id(n), "label")
	u.Props["text"] = alt
	return u
}

var svgSkipped = map[string]bool{"script": true, "foreignobject": true, "foreignObject": true, "image": true, "style": true, "a": true,
	"animate": true, "set": true, "animatetransform": true, "animateTransform": true}

func (c *compiler) vector(n *node, st style) *ui.Node {
	size := func(k string) float64 {
		if px, ok := pixels(st[k], 16); ok {
			return px
		}
		f, _ := strconv.ParseFloat(strings.TrimSuffix(n.get(k), "px"), 64)
		return f
	}
	var vw, vh float64
	if f := strings.Fields(strings.ReplaceAll(n.get("viewBox"), ",", " ")); len(f) == 4 {
		vw, _ = strconv.ParseFloat(f[2], 64)
		vh, _ = strconv.ParseFloat(f[3], 64)
	}
	w, h := size("width"), size("height")
	if w <= 0 {
		w = vw
	}
	if h <= 0 {
		h = vh
	}
	if !(w > 0 && h > 0 && w < 100000 && h < 100000) {
		c.d.note("element: svg without a size")
		return nil
	}
	if !(vw > 0 && vh > 0) {
		vw, vh = w, h
	}
	var b strings.Builder
	var put func(x *node)
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace
	put = func(x *node) {
		if b.Len() > 256*1024 {
			return
		}
		if x.tag == textTag {
			b.WriteString(esc(x.text))
			return
		}
		if svgSkipped[x.tag] {
			c.d.note("svg element: %s", x.tag)
			return
		}
		b.WriteString("<" + x.tag)
		for _, a := range x.attrs {
			lk, lv := strings.ToLower(a.name), strings.ToLower(a.val)
			if strings.HasPrefix(lk, "on") || strings.HasSuffix(lk, "href") && !strings.HasPrefix(lv, "#") ||
				strings.Contains(lv, "url(") && !strings.Contains(lv, "url(#") || lk == "xmlns" {
				continue
			}
			v := a.val
			if strings.Contains(v, "var(") {
				v, _ = resolve(v, st, 0)
			}
			b.WriteString(" " + a.name + `="` + esc(v) + `"`)
		}
		if x == n {
			b.WriteString(` xmlns="http://www.w3.org/2000/svg"`)
		}
		b.WriteString(">")
		for _, k := range x.kids {
			put(k)
		}
		b.WriteString("</" + x.tag + ">")
	}
	put(n)
	if b.Len() > 256*1024 {
		c.d.note("element: svg larger than 256 KiB")
		return nil
	}
	alt := n.get("aria-label")
	if alt == "" {
		elements(n, func(k *node) bool {
			if k.tag == "title" {
				alt = textOf(k)
				return false
			}
			return true
		})
	}
	if alt == "" {
		alt = "drawing"
	}
	u := c.make(c.id(n), "canvas")
	u.Props["alt"] = alt
	u.Props["viewBox"] = []ui.Value{0.0, 0.0, vw, vh}
	u.Props["layers"] = []ui.Value{map[string]ui.Value{"key": "a", "x": 0.0, "y": 0.0, "w": vw, "h": vh, "svg": b.String()}}
	return u
}

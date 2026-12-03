// SPDX-License-Identifier: GPL-3.0-or-later

package qss

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Run is a stretch of rich text in one style.
type Run struct {
	Text   string
	Fg     *Color
	Bg     *Color
	Bold   bool
	Italic bool
	Under  bool
	Strike bool
	Size   float64 // pt, 0 inherits
	Font   string
	Link   string // an <a href>
}

// Rich is label text: lines of runs and the alignment of the text block.
type Rich struct {
	Lines [][]Run
	Align string // left | center | right ("" left)
}

// Text is the plain text, lines joined with "\n".
func (r Rich) Text() string {
	var b strings.Builder
	for i, l := range r.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, run := range l {
			b.WriteString(run.Text)
		}
	}
	return b.String()
}

// ParseHTML reads Qt's rich-text subset as Mudlet labels receive it (Qt::AutoText: text without
// a tag is plain and keeps its line breaks). Honoured: b strong i em u s strike del font(color
// size face) span/div/p (style color, background-color, font-size, font-weight, font-style,
// text-decoration, text-align; align attribute) center br p/div line breaks h1-h6 (bold) a(href)
// img (its alt text, or "[image]") tr (a line) td/th (a space) pre and the HTML entities. Everything
// else is dropped and its text kept.
func ParseHTML(s string) Rich {
	if !strings.Contains(s, "<") {
		var r Rich
		for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			r.Lines = append(r.Lines, []Run{{Text: entities(l)}})
		}
		return r
	}
	p := &htmlParser{stack: []Run{{}}}
	p.lines = [][]Run{nil}
	i := 0
	for i < len(s) {
		if s[i] == '<' {
			end := strings.IndexByte(s[i:], '>')
			if end < 0 {
				p.text(s[i:])
				break
			}
			tag := s[i+1 : i+end]
			i += end + 1
			if strings.HasPrefix(tag, "!--") {
				if j := strings.Index(s[i-end-1:], "-->"); j >= 0 {
					i = i - end - 1 + j + 3
				}
				continue
			}
			p.tag(tag)
			continue
		}
		j := strings.IndexByte(s[i:], '<')
		if j < 0 {
			j = len(s) - i
		}
		p.text(s[i : i+j])
		i += j
	}
	// drop trailing empty lines a closing block left
	for len(p.lines) > 1 && len(p.lines[len(p.lines)-1]) == 0 {
		p.lines = p.lines[:len(p.lines)-1]
	}
	return Rich{Lines: p.lines, Align: p.align}
}

type htmlParser struct {
	stack     []Run    // inherited style per open tag
	names     []string // open tag names
	lines     [][]Run
	align     string
	pre       int
	lastSpace bool
}

func (p *htmlParser) cur() Run { return p.stack[len(p.stack)-1] }

func (p *htmlParser) newline() {
	p.lines = append(p.lines, nil)
	p.lastSpace = true
}

// block starts a new line unless the current one is empty.
func (p *htmlParser) block() {
	if l := p.lines[len(p.lines)-1]; len(l) > 0 {
		p.newline()
	}
	p.lastSpace = true
}

func (p *htmlParser) text(t string) {
	t = entities(t)
	if p.pre == 0 {
		var b strings.Builder
		for _, r := range t {
			if r == ' ' || r == '\n' || r == '\t' || r == '\r' {
				if !p.lastSpace {
					b.WriteByte(' ')
					p.lastSpace = true
				}
				continue
			}
			b.WriteRune(r)
			p.lastSpace = false
		}
		t = b.String()
		if t == "" {
			return
		}
		t = strings.ReplaceAll(t, " ", " ")
		p.emit(t)
		return
	}
	for i, part := range strings.Split(t, "\n") {
		if i > 0 {
			p.newline()
		}
		if part != "" {
			p.emit(part)
		}
	}
}

func (p *htmlParser) emit(t string) {
	run := p.cur()
	run.Text = t
	l := &p.lines[len(p.lines)-1]
	if n := len(*l); n > 0 && sameStyle((*l)[n-1], run) {
		(*l)[n-1].Text += t
		return
	}
	*l = append(*l, run)
}

func sameStyle(a, b Run) bool {
	a.Text, b.Text = "", ""
	return colorEq(a.Fg, b.Fg) && colorEq(a.Bg, b.Bg) && a.Bold == b.Bold && a.Italic == b.Italic &&
		a.Under == b.Under && a.Strike == b.Strike && a.Size == b.Size && a.Font == b.Font && a.Link == b.Link
}

func colorEq(a, b *Color) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (p *htmlParser) tag(raw string) {
	raw = strings.TrimSpace(raw)
	closing := strings.HasPrefix(raw, "/")
	raw = strings.TrimPrefix(raw, "/")
	self := strings.HasSuffix(raw, "/")
	raw = strings.TrimSpace(strings.TrimSuffix(raw, "/"))
	name, rest, _ := strings.Cut(raw, " ")
	name = strings.ToLower(strings.TrimSpace(name))
	if closing {
		p.close(name)
		return
	}
	attrs := parseAttrs(rest)
	switch name {
	case "br":
		p.newline()
		return
	case "img":
		alt := attrs["alt"]
		if alt == "" {
			alt = "[image]"
		}
		p.emit(alt)
		p.lastSpace = false
		return
	case "hr":
		p.block()
		p.emit("────────")
		p.newline()
		return
	case "meta", "link", "input", "col", "area", "base", "wbr", "!doctype":
		return
	}
	run := p.cur()
	switch name {
	case "b", "strong", "th":
		run.Bold = true
	case "i", "em", "cite", "var":
		run.Italic = true
	case "u", "ins":
		run.Under = true
	case "s", "strike", "del":
		run.Strike = true
	case "h1", "h2", "h3", "h4", "h5", "h6":
		run.Bold = true
		p.block()
	case "a":
		if h := attrs["href"]; h != "" {
			run.Link = h
			run.Under = true
		}
	case "font":
		if c, ok := ParseColor(attrs["color"]); ok {
			run.Fg = &c
		}
		if f := attrs["face"]; f != "" {
			run.Font = f
		}
		if sz, ok := number(attrs["size"]); ok && !strings.ContainsAny(attrs["size"], "+-") {
			// HTML sizes 1-7 to points, as Qt maps them
			pts := map[int]float64{1: 8, 2: 10, 3: 12, 4: 14, 5: 18, 6: 24, 7: 36}
			if v, ok := pts[int(sz)]; ok {
				run.Size = v
			}
		}
	case "pre":
		p.pre++
		p.block()
	case "p", "div", "center", "tr", "li", "ul", "ol", "table", "blockquote", "body", "html":
		if name != "body" && name != "html" && name != "table" {
			p.block()
		}
		if name == "center" {
			p.setAlign("center")
		}
	case "td":
		if l := p.lines[len(p.lines)-1]; len(l) > 0 && !p.lastSpace {
			p.emit(" ")
			p.lastSpace = true
		}
	}
	if a := strings.ToLower(attrs["align"]); a != "" {
		p.setAlign(a)
	}
	if st := attrs["style"]; st != "" {
		d := decls(st)
		if d.Fg != nil {
			run.Fg = d.Fg
		}
		if d.Bg != nil && d.Bg.A > 0 {
			run.Bg = d.Bg
		}
		if d.FontSize > 0 {
			run.Size = d.FontSize
		}
		if d.Bold {
			run.Bold = true
		}
		if d.Italic {
			run.Italic = true
		}
		if d.Under {
			run.Under = true
		}
		if d.Font != "" {
			run.Font = d.Font
		}
		if d.Align != "" {
			p.setAlign(d.Align)
		}
	}
	if self {
		return
	}
	p.stack = append(p.stack, run)
	p.names = append(p.names, name)
}

func (p *htmlParser) setAlign(a string) {
	switch a {
	case "center", "middle":
		p.align = "center"
	case "right":
		p.align = "right"
	case "left", "justify":
		if p.align == "" {
			p.align = "left"
		}
	}
}

func (p *htmlParser) close(name string) {
	for i := len(p.names) - 1; i >= 0; i-- {
		if p.names[i] != name {
			continue
		}
		p.names = p.names[:i]
		p.stack = p.stack[:i+1]
		switch name {
		case "pre":
			p.pre--
			p.block()
		case "p", "div", "center", "tr", "li", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "ul", "ol":
			p.block()
		}
		return
	}
}

func parseAttrs(s string) map[string]string {
	out := map[string]string{}
	for {
		s = strings.TrimSpace(s)
		if s == "" {
			return out
		}
		eq := strings.IndexAny(s, "= ")
		if eq < 0 {
			out[strings.ToLower(s)] = ""
			return out
		}
		key := strings.ToLower(strings.TrimSpace(s[:eq]))
		s = strings.TrimSpace(s[eq:])
		if !strings.HasPrefix(s, "=") {
			out[key] = ""
			continue
		}
		s = strings.TrimSpace(s[1:])
		var val string
		if s != "" && (s[0] == '"' || s[0] == '\'') {
			q := s[0]
			end := strings.IndexByte(s[1:], q)
			if end < 0 {
				val, s = s[1:], ""
			} else {
				val, s = s[1:1+end], s[2+end:]
			}
		} else {
			end := strings.IndexByte(s, ' ')
			if end < 0 {
				val, s = s, ""
			} else {
				val, s = s[:end], s[end:]
			}
		}
		out[key] = entities(val)
	}
}

var entityNames = map[string]string{"amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'", "nbsp": " ",
	"copy": "©", "reg": "®", "deg": "°", "middot": "·", "bull": "•", "hellip": "…", "mdash": "—", "ndash": "–",
	"laquo": "«", "raquo": "»", "times": "×", "larr": "←", "rarr": "→", "uarr": "↑", "darr": "↓"}

func entities(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '&')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		s = s[i:]
		j := strings.IndexByte(s, ';')
		if j < 0 || j > 10 {
			b.WriteByte('&')
			s = s[1:]
			continue
		}
		name := s[1:j]
		switch {
		case strings.HasPrefix(name, "#x") || strings.HasPrefix(name, "#X"):
			if v, err := strconv.ParseUint(name[2:], 16, 32); err == nil && utf8.ValidRune(rune(v)) {
				b.WriteRune(rune(v))
			}
		case strings.HasPrefix(name, "#"):
			if v, err := strconv.ParseUint(name[1:], 10, 32); err == nil && utf8.ValidRune(rune(v)) {
				b.WriteRune(rune(v))
			}
		default:
			if e, ok := entityNames[strings.ToLower(name)]; ok {
				b.WriteString(e)
			} else {
				b.WriteString(s[:j+1])
			}
		}
		s = s[j+1:]
	}
}

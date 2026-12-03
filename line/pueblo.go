// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"strconv"
	"strings"
)

// puebloTag handles a tag in Pueblo mode. Outside an HTML section only the switches into HTML are
// recognised; everything else stays text. In HTML, known tags style, link or break; unknown tags
// are removed and their text kept (docs/design/10-mxp-pueblo.md, Pueblo).
func (d *Decoder) puebloTag(name, rest string) bool {
	a := parseArgs(rest)
	if !d.html {
		switch {
		case name == "/xch_mudtext":
			d.html = true
			return true
		case name == "img" && isHTMLMode(a.get("xch_mode", -1)):
			d.html = true
			return true
		}
		return false
	}
	closing := strings.HasPrefix(name, "/")
	base := strings.TrimPrefix(name, "/")
	if closing {
		switch base {
		case "p":
			d.breakLine()
		case "ul", "ol":
			if n := len(d.lists); n > 0 {
				d.lists = d.lists[:n-1]
			}
		case "xch_mudtext":
			d.html = true
		}
		for i := len(d.stack) - 1; i >= 0; i-- {
			if d.stack[i].tag == base {
				d.closeTo(i)
				break
			}
		}
		return true
	}
	switch base {
	case "b", "strong":
		d.push(base, false, func(st *style) { st.attr |= Bold })
	case "i", "em":
		d.push(base, false, func(st *style) { st.attr |= Italic })
	case "u":
		d.push(base, false, func(st *style) { st.attr |= Underline })
	case "tt", "pre", "center":
		d.push(base, false, func(st *style) { st.tags = append(st.tags, "pueblo:"+base) })
	case "font":
		fg, bg := a.get("color", -1), a.get("bgcolor", -1)
		d.push(base, false, func(st *style) { applyColors(st, fg, bg) })
	case "h1", "h2", "h3", "h4", "h5", "h6":
		d.push(base, false, func(st *style) {
			st.attr |= Bold
			if base == "h1" || base == "h2" {
				st.attr |= Underline
			}
		})
	case "a":
		var l *Link
		if cmd, ok := a.kv["xch_cmd"]; ok {
			l = &Link{Kind: LinkSend, Action: cmd, Hrefs: []string{cmd}, Hint: a.get("xch_hint", -1), Source: "pueblo"}
		} else if href := a.get("href", -1); href != "" {
			l = &Link{Kind: LinkURL, URL: href, Hint: a.get("xch_hint", -1), Source: "pueblo"}
		}
		d.push(base, false, func(st *style) { st.link = l })
	case "br":
		d.breakLine()
	case "p":
		if len(d.cur) > 0 {
			d.breakLine()
		}
	case "hr":
		if len(d.cur) > 0 {
			d.breakLine()
		}
		d.cur = append(d.cur, Span{Tags: []string{"hr"}})
		d.breakLine()
	case "ul":
		d.lists = append(d.lists, -1)
	case "ol":
		d.lists = append(d.lists, 0)
	case "li":
		if len(d.cur) > 0 {
			d.breakLine()
		}
		if n := len(d.lists); n > 0 && d.lists[n-1] >= 0 {
			d.lists[n-1]++
			d.text(strconv.Itoa(d.lists[n-1]) + ". ")
		} else {
			d.text("• ")
		}
	case "xch_mudtext":
		d.html = false
	case "img":
		if m := a.get("xch_mode", -1); m != "" {
			d.html = isHTMLMode(m)
			return true
		}
		d.res.Events = append(d.res.Events, IgnoredEvent{Tag: "img"})
	case "xch_page", "xch_pane", "xch_sound", "bgsound":
		d.res.Events = append(d.res.Events, IgnoredEvent{Tag: base})
	}
	return true
}

func isHTMLMode(m string) bool {
	m = strings.ToLower(m)
	return m == "html" || m == "purehtml"
}

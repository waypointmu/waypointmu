// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"strconv"
	"strings"
)

// pmode is Pueblo's text mode. A world starts in text; the game switches with <img xch_mode=...>
// and the <xch_mudtext> element:
//
//	text      tags are shown as the text they are (the mode before the game turns HTML on)
//	html      HTML tags are interpreted; a newline from the game still ends the line
//	purehtml  HTML tags are interpreted and a newline is only white space: the line ends where the
//	          game writes <br>, <p>, <hr> or another block tag (a game in this mode ends each of its
//	          lines with "<BR>\n" and writes a bare "\n" when it wants no break)
type pmode uint8

const (
	pmText pmode = iota
	pmHTML
	pmPure
)

// PuebloMode is Pueblo's text mode now: "text", "html" or "purehtml". A program that restarts
// keeps the connection but not the decoder, and the game does not send its switch again: it carries
// this over (SetPuebloMode) with the fact that the banner was answered.
func (d *Decoder) PuebloMode() string {
	switch d.pmode {
	case pmHTML:
		return "html"
	case pmPure:
		return "purehtml"
	}
	return "text"
}

// SetPuebloMode restores a mode PuebloMode named. It does nothing until Pueblo is on.
func (d *Decoder) SetPuebloMode(mode string) {
	if d.puebloOn {
		d.xchMode(mode)
	}
}

// htmlOn reports whether Pueblo is interpreting HTML now.
func (d *Decoder) htmlOn() bool { return d.pmode != pmText }

// setPMode switches mode. Leaving purehtml ends the line it was carrying.
func (d *Decoder) setPMode(m pmode) {
	if d.pmode == pmPure && m != pmPure && len(d.cur) > 0 {
		d.flushLine()
	}
	d.pmode = m
	if m != pmText {
		d.htmlKind = m
	}
}

// xchMode applies an xch_mode value. It reports false for a name that is not a mode.
func (d *Decoder) xchMode(v string) bool {
	switch strings.ToLower(v) {
	case "text":
		d.setPMode(pmText)
	case "html":
		d.setPMode(pmHTML)
	case "purehtml":
		d.setPMode(pmPure)
	default:
		return false
	}
	return true
}

// blockBreak ends the line being built, if there is one: the start and end of a block element.
func (d *Decoder) blockBreak() {
	if len(d.cur) > 0 {
		d.flushLine()
	}
}

// puebloBlocks are the elements whose start and end break the line.
var puebloBlocks = map[string]bool{
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"ul": true, "ol": true, "dl": true, "pre": true, "blockquote": true, "div": true,
	"center": true, "table": true, "tr": true,
}

// puebloTag handles a tag in Pueblo mode. In text mode only the switches into HTML are recognised
// and everything else stays text. In HTML, known tags style, link, break or draw; unknown tags are
// removed and their text kept (docs/design/10-mxp-pueblo.md, Pueblo).
func (d *Decoder) puebloTag(name, rest string) bool {
	a := parseArgs(rest)
	if d.pmode != pmText {
		d.expandArgs(a)
	}
	if d.pmode == pmText {
		switch {
		case name == "/xch_mudtext":
			d.setPMode(d.htmlKind)
			return true
		case name == "img":
			if m := a.get("xch_mode", -1); m != "" {
				return d.xchMode(m)
			}
		}
		return false
	}
	closing := strings.HasPrefix(name, "/")
	base := strings.TrimPrefix(name, "/")
	if closing {
		switch base {
		case "p":
			d.flushLine()
		case "ul", "ol":
			if n := len(d.lists); n > 0 {
				d.lists = d.lists[:n-1]
			}
		case "xch_mudtext":
			d.setPMode(d.htmlKind)
		case "tr", "table":
			d.cellOnRow = false
		}
		for i := len(d.stack) - 1; i >= 0; i-- {
			if d.stack[i].tag == base {
				d.closeTo(i)
				break
			}
		}
		if puebloBlocks[base] {
			d.blockBreak()
		}
		return true
	}
	if puebloBlocks[base] {
		d.blockBreak()
	}
	switch base {
	case "b", "strong":
		d.push(base, false, func(st *style) { st.attr |= Bold })
	case "i", "em", "cite", "var", "dfn":
		d.push(base, false, func(st *style) { st.attr |= Italic })
	case "u", "ins":
		d.push(base, false, func(st *style) { st.attr |= Underline })
	case "s", "strike", "del":
		d.push(base, false, func(st *style) { st.attr |= Strike })
	case "tt", "code", "kbd", "samp", "pre", "center":
		tag := base
		if tag == "code" || tag == "kbd" || tag == "samp" {
			tag = "tt"
		}
		d.push(base, false, func(st *style) { st.tags = append(st.tags, "pueblo:"+tag) })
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
			cmd = singleLine(cmd)
			l = &Link{Kind: LinkSend, Action: cmd, Hrefs: []string{cmd}, Hint: a.get("xch_hint", -1), Source: "pueblo"}
		} else if href := a.get("href", -1); href != "" {
			l = d.urlLink(href, a.get("xch_hint", -1), "", "pueblo")
		}
		d.push(base, false, func(st *style) { st.link = l })
	case "br":
		d.flushLine()
	case "p":
		d.blockBreak()
	case "hr":
		d.blockBreak()
		d.cur = append(d.cur, Span{Tags: []string{"hr"}})
		d.flushLine()
	case "ul":
		d.lists = append(d.lists, -1)
	case "ol":
		d.lists = append(d.lists, 0)
	case "li":
		d.blockBreak()
		if n := len(d.lists); n > 0 && d.lists[n-1] >= 0 {
			d.lists[n-1]++
			d.text(strconv.Itoa(d.lists[n-1]) + ". ")
		} else {
			d.text("• ")
		}
	case "dt":
		d.blockBreak()
	case "dd":
		d.blockBreak()
		d.text("    ")
	case "tr":
		d.cellOnRow = false
	case "td", "th":
		if d.cellOnRow {
			d.text("  ")
		}
		d.cellOnRow = true
		if base == "th" {
			d.push(base, false, func(st *style) { st.attr |= Bold })
		}
	case "xch_mudtext":
		d.setPMode(pmText)
	case "img":
		if m := a.get("xch_mode", -1); m != "" {
			d.xchMode(m)
			if a.get("src", -1) == "" {
				return true
			}
		}
		if !d.puebloImage(a) {
			d.res.Events = append(d.res.Events, IgnoredEvent{Tag: "img"})
		}
	case "xch_page":
		if what := strings.Fields(strings.ToLower(a.get("clear", -1))); len(what) > 0 {
			d.blockBreak()           // what was carried over is part of what is cleared, so it is shown first
			for _, w := range what { // a game may name several: clear="LINKS PLUGINS"
				d.res.Events = append(d.res.Events, ClearEvent{What: w, After: len(d.res.Lines)})
			}
		} else {
			d.res.Events = append(d.res.Events, IgnoredEvent{Tag: base})
		}
	case "xch_pane", "xch_sound", "bgsound":
		d.res.Events = append(d.res.Events, IgnoredEvent{Tag: base})
	}
	return true
}

// Limits on what a game can put in an image's attributes.
const (
	maxImageSrc  = 2048
	maxImageAlt  = 200
	maxImageSide = 4096
)

// puebloImage adds a picture for <img src=... alt=... width=... height=... align=...>. It reports
// false when the tag names no source.
func (d *Decoder) puebloImage(a *tagArgs) bool {
	src := a.get("src", -1)
	if src == "" {
		return false
	}
	d.addImage(&Image{
		Src:    clip(src, maxImageSrc),
		Alt:    clip(a.get("alt", -1), maxImageAlt),
		Width:  imageSide(a.get("width", -1)),
		Height: imageSide(a.get("height", -1)),
		Align:  imageAlign(a.get("align", -1)),
		Source: "pueblo",
	})
	return true
}

// mxpImage adds a picture for <IMAGE FName=... URL=... T=... H=... W=... HSPACE=... VSPACE=...
// ALIGN=... ISMAP>. The picture's address is the URL (a base ending in "/") followed by FName; with
// no URL the name is relative to a folder we do not know, and the span shows its text only.
func (d *Decoder) mxpImage(a *tagArgs) {
	name, base := a.get("fname", 0), a.get("url", 1)
	if name == "" {
		return
	}
	src := name
	if base != "" {
		src = base
		if !strings.HasSuffix(src, "/") {
			src += "/"
		}
		src += strings.TrimLeft(name, "/")
	}
	d.addImage(&Image{
		Src:    clip(src, maxImageSrc),
		Height: imageSide(a.get("h", 3)),
		Width:  imageSide(a.get("w", 4)),
		Align:  imageAlign(a.get("align", 7)),
		Source: "mxp",
	})
}

// addImage puts a picture span on the line. Its Text is what a head that cannot draw it shows.
func (d *Decoder) addImage(img *Image) {
	text := img.Alt
	if text == "" {
		text = "[" + imageName(img.Src) + "]"
	}
	d.cur = append(d.cur, Span{Text: text, Fg: d.st.fg, Bg: d.st.bg, Attr: d.st.attr, Link: d.st.link, Image: img})
}

// imageName is the file name a picture's address ends in, for the text shown in its place.
func imageName(src string) string {
	if i := strings.IndexAny(src, "?#"); i >= 0 {
		src = src[:i]
	}
	src = strings.TrimRight(src, "/")
	if i := strings.LastIndexByte(src, '/'); i >= 0 {
		src = src[i+1:]
	}
	if src == "" {
		return "image"
	}
	return clip(src, 60)
}

func imageSide(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return 0
	}
	return min(n, maxImageSide)
}

func imageAlign(v string) string {
	switch v = strings.ToLower(strings.TrimSpace(v)); v {
	case "left", "right", "top", "middle", "bottom":
		return v
	}
	return ""
}

// clip cuts s to at most n bytes without splitting a character.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// singleLine makes a command from a link one line: control characters (a newline, a carriage
// return) are dropped, so a link can only ever send what it shows as one command.
func singleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

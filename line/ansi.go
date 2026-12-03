// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"strconv"
	"strings"
)

// ANSI renders the line as text with ANSI SGR colour and attributes, for clients whose output
// pipeline is an ANSI text stream (wpmu's terminal, rendered SWP text). Each link span is wrapped
// in an OSC 8 hyperlink whose URI is what linkURI returns for it (nil or "" leaves the span
// unwrapped). The plain text of the result, with every escape sequence removed, is l.Text().
func (l Line) ANSI(linkURI func(*Link) string) string {
	var b strings.Builder
	prev := Span{}
	open := false
	for _, s := range l.Spans {
		if s.Text == "" {
			continue
		}
		if s.Fg != prev.Fg || s.Bg != prev.Bg || s.Attr != prev.Attr || !open {
			b.WriteString(sgr(s))
			prev, open = s, true
		}
		uri := ""
		if s.Link != nil && linkURI != nil {
			uri = linkURI(s.Link)
		}
		if uri != "" {
			b.WriteString("\x1b]8;;")
			b.WriteString(uri)
			b.WriteString("\x1b\\")
		}
		b.WriteString(s.Text)
		if uri != "" {
			b.WriteString("\x1b]8;;\x1b\\")
		}
	}
	if open && (prev.Fg != Color{} || prev.Bg != Color{} || prev.Attr != 0) {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// sgr is the full SGR sequence for a span's style, starting from a reset.
func sgr(s Span) string {
	p := []string{"0"}
	for _, a := range []struct {
		bit  Attr
		code string
	}{{Bold, "1"}, {Dim, "2"}, {Italic, "3"}, {Underline, "4"}, {Blink, "5"}, {Reverse, "7"}, {Hidden, "8"}, {Strike, "9"}, {Overline, "53"}} {
		if s.Attr&a.bit != 0 {
			p = append(p, a.code)
		}
	}
	p = appendColor(p, s.Fg, 30, 90, 38)
	p = appendColor(p, s.Bg, 40, 100, 48)
	return "\x1b[" + strings.Join(p, ";") + "m"
}

func appendColor(p []string, c Color, base, bright, ext int) []string {
	switch c.Kind {
	case Indexed:
		switch {
		case c.Index < 8:
			return append(p, strconv.Itoa(base+int(c.Index)))
		case c.Index < 16:
			return append(p, strconv.Itoa(bright+int(c.Index)-8))
		default:
			return append(p, strconv.Itoa(ext), "5", strconv.Itoa(int(c.Index)))
		}
	case RGB:
		return append(p, strconv.Itoa(ext), "2", strconv.Itoa(int(c.RGB>>16&0xff)), strconv.Itoa(int(c.RGB>>8&0xff)), strconv.Itoa(int(c.RGB&0xff)))
	}
	return p
}

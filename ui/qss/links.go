// SPDX-License-Identifier: GPL-3.0-or-later

package qss

import (
	"strings"
)

// LinkStyle is how a label shows its links (Mudlet's setLinkStyle): colours as the CSS colour
// texts the script gave ("" keeps the default), and whether links are underlined.
type LinkStyle struct {
	Color, Visited string
	NoUnderline    bool
}

// Empty reports whether the style sets no colour (and so changes nothing).
func (ls LinkStyle) Empty() bool { return ls.Color == "" && ls.Visited == "" }

type styledAnchor struct{ styled, original string }

// LinkStyler writes a label's link style into the anchors of the rich text it shows, as Qt's
// text document ignores a widget's link palette once a sheet is set (Mudlet's TLabelModel). It
// remembers what it wrote, so text read back from the label and shown again gets its own
// anchors back before they are styled anew, and a reset gives the text back as it was written.
type LinkStyler struct {
	Style   LinkStyle
	Visited map[string]bool // hrefs of links followed (drawn in Style.Visited)

	unstyled, styled string
	anchors          []styledAnchor
}

// Text styles text the label is given; current is the text the label shows now (an image in
// its place empties it, and then nothing written before is taken back out).
func (s *LinkStyler) Text(text, current string) string {
	return s.styleLinks(s.withoutInjected(text, current))
}

// Restyle is the last text given, styled with the current style.
func (s *LinkStyler) Restyle() string { return s.styleLinks(s.unstyled) }

func (s *LinkStyler) withoutInjected(text, current string) string {
	if len(s.anchors) == 0 || current != s.styled {
		return text
	}
	var out strings.Builder
	copied := 0
	restored := make([]bool, len(s.anchors))
	for _, loc := range anchorTag.FindAllStringIndex(text, -1) {
		tag := text[loc[0]:loc[1]]
		for i, a := range s.anchors {
			if !restored[i] && a.styled == tag {
				out.WriteString(text[copied:loc[0]])
				out.WriteString(a.original)
				copied = loc[1]
				restored[i] = true
				break
			}
		}
	}
	out.WriteString(text[copied:])
	return out.String()
}

func (s *LinkStyler) styleLinks(text string) string {
	s.unstyled, s.styled, s.anchors = text, text, nil
	ls := s.Style
	if ls.Empty() || !ContainsAnchor(text) {
		return text
	}
	var out strings.Builder
	copied := 0
	for _, m := range anchorTag.FindAllStringSubmatchIndex(text, -1) {
		tag := text[m[0]:m[1]]
		href, other := text[m[2]:m[3]], text[m[4]:m[5]]
		url := href[1 : len(href)-1]
		style := ""
		if s.Visited[url] && ls.Visited != "" {
			style += "color: " + htmlEscape.Replace(ls.Visited) + "; "
		} else if ls.Color != "" {
			style += "color: " + htmlEscape.Replace(ls.Color) + "; "
		}
		if ls.NoUnderline {
			style += "text-decoration: none; "
		}
		if style == "" {
			continue
		}
		repl := "<a href=" + href + ` style="` + strings.TrimSpace(style) + `"` + withoutStyleAttrs(other) + ">"
		out.WriteString(text[copied:m[0]])
		out.WriteString(repl)
		copied = m[1]
		s.anchors = append(s.anchors, styledAnchor{styled: repl, original: tag})
	}
	out.WriteString(text[copied:])
	s.styled = out.String()
	return s.styled
}

// htmlEscape is QString::toHtmlEscaped.
var htmlEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

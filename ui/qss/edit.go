// SPDX-License-Identifier: GPL-3.0-or-later

package qss

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Editing a style sheet or a label's HTML as text, the way Qt widgets' owners do: a background
// colour written into the sheet, a background image taken out of it, link colours written into
// the anchors of rich text. The results are text, so a sheet stays exactly what its author wrote
// except for the one declaration changed.

var bgColorDecl = regexp.MustCompile(`(^|[^-\w])background-color\s*:[^;]*;`)

// WithBackgroundColor writes c as the sheet's background-color declaration: every existing one
// (outside or inside a rule) is replaced, else one is added on a line of its own.
func WithBackgroundColor(sheet string, c Color) string {
	decl := fmt.Sprintf("background-color: rgba(%d, %d, %d, %d);", c.R, c.G, c.B, c.A)
	if bgColorDecl.MatchString(sheet) {
		return bgColorDecl.ReplaceAllStringFunc(sheet, func(m string) string {
			sub := bgColorDecl.FindStringSubmatch(m)
			return sub[1] + decl
		})
	}
	if sheet != "" && !strings.HasSuffix(sheet, "\n") {
		sheet += "\n"
	}
	return sheet + decl
}

// pastQuoteOrComment returns the index after the quoted string or comment starting at i, or i.
func pastQuoteOrComment(s []rune, i int) int {
	c := s[i]
	if c == '"' || c == '\'' {
		j := i + 1
		for j < len(s) && s[j] != c {
			if s[j] == '\\' {
				j += 2
			} else {
				j++
			}
		}
		return min(j+1, len(s))
	}
	if c == '/' && i+1 < len(s) && s[i+1] == '*' {
		for j := i + 2; j+1 < len(s); j++ {
			if s[j] == '*' && s[j+1] == '/' {
				return j + 2
			}
		}
		return len(s)
	}
	return i
}

func pastBackgroundImage(s []rune, i int) int {
	const prop = "background-image"
	if len(s)-i < len(prop) || !strings.EqualFold(string(s[i:i+len(prop)]), prop) {
		return i
	}
	j := i + len(prop)
	for j < len(s) && unicode.IsSpace(s[j]) {
		j++
	}
	if j == len(s) || s[j] != ':' {
		return i
	}
	paren := 0
	for j++; j < len(s); j++ {
		if k := pastQuoteOrComment(s, j); k != j {
			j = k - 1
			continue
		}
		switch c := s[j]; {
		case c == '(':
			paren++
		case c == ')' && paren > 0:
			paren--
		case paren == 0 && c == ';':
			return j + 1
		case paren == 0 && c == '}':
			return j
		}
	}
	return j
}

// WithoutBackgroundImage takes the background-image declarations that stand outside any rule
// out of a sheet (whatever case the property is written in), passing over comments, quoted text
// and parentheses; declarations inside a rule ({...}) are left alone.
func WithoutBackgroundImage(sheet string) string {
	s := []rune(sheet)
	var out strings.Builder
	copied, braces, paren := 0, 0, 0
	canStart := true
	for i := 0; i < len(s); {
		if k := pastQuoteOrComment(s, i); k != i {
			if s[i] != '/' {
				canStart = false
			}
			i = k
			continue
		}
		c := s[i]
		if c == '(' {
			paren++
		} else if c == ')' && paren > 0 {
			paren--
		}
		if paren > 0 {
			i++
			continue
		}
		if braces == 0 && canStart {
			if end := pastBackgroundImage(s, i); end != i {
				out.WriteString(string(s[copied:i]))
				copied, i = end, end
				continue
			}
		}
		if c == '{' {
			braces++
		} else if c == '}' && braces > 0 {
			braces--
		}
		if !unicode.IsSpace(c) {
			canStart = c == ';' || c == '}'
		}
		i++
	}
	out.WriteString(string(s[copied:]))
	return out.String()
}

// ContainsAnchor reports whether rich text has an <a ...> tag.
func ContainsAnchor(text string) bool {
	closeAt := -1
	for at := strings.IndexByte(text, '<'); at >= 0 && at+2 < len(text); {
		name := text[at+1]
		if (name == 'a' || name == 'A') && isSpaceByte(text[at+2]) {
			if closeAt < at {
				c := strings.IndexByte(text[at+3:], '>')
				if c < 0 {
					return false
				}
				closeAt = at + 3 + c
			}
			next := strings.IndexByte(text[at+3:], '<')
			if next < 0 || closeAt < at+3+next {
				return true
			}
		}
		n := strings.IndexByte(text[at+1:], '<')
		if n < 0 {
			break
		}
		at += 1 + n
	}
	return false
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

var (
	anchorTag  = regexp.MustCompile(`<a\s+href=("[^"]*"|'[^']*')([^>]*)>`)
	anchorAttr = regexp.MustCompile(`^\s*([^\s=>"']+)(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>"']*))?`)
)

func withoutStyleAttrs(attrs string) string {
	var out strings.Builder
	at := 0
	for at < len(attrs) {
		m := anchorAttr.FindStringSubmatchIndex(attrs[at:])
		if m == nil || m[1] == 0 {
			break
		}
		if !strings.EqualFold(attrs[at+m[2]:at+m[3]], "style") {
			out.WriteString(attrs[at : at+m[1]])
		}
		at += m[1]
	}
	out.WriteString(attrs[at:])
	return out.String()
}

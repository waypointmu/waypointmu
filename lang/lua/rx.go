// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/gtfparser/pcre"
)

// rx is a compiled PCRE2 pattern (gtfparser/pcre) with the small surface the runtime needs.
// Lua trigger, alias and wpmu.regex patterns use PCRE syntax, as Mudlet's do: backreferences,
// lookaround, atomic groups and possessive quantifiers work. Subjects are UTF-8.
type rx struct {
	re    *pcre.Regexp
	names []string
}

func compileRx(expr string) (*rx, error) {
	re, err := pcre.Compile(expr, pcre.Options{UTF: true})
	if err != nil {
		return nil, err
	}
	return &rx{re: re, names: re.CaptureNames()}, nil
}

// index returns the offset vector of the leftmost match in s, or nil.
func (x *rx) index(s string) []int { return x.re.Match(s, 0, false) }

func (x *rx) match(s string) bool { return x.index(s) != nil }

// subexpNames: index is the group number; "" for unnamed groups and group 0.
func (x *rx) subexpNames() []string { return x.names }

// replaceAll replaces every non-overlapping match in s. In repl, $1 or ${1} is a group by number,
// ${name} a named group, $$ a literal $. A group that did not participate expands to "".
func (x *rx) replaceAll(s, repl string) string {
	var out strings.Builder
	pos, last := 0, 0
	for pos <= len(s) {
		m := x.re.Match(s, pos, false)
		if m == nil {
			break
		}
		out.WriteString(s[last:m[0]])
		x.expand(&out, repl, s, m)
		last = m[1]
		if m[1] == m[0] {
			if m[1] >= len(s) {
				pos = len(s) + 1
				break
			}
			// empty match: copy one rune and move on
			_, n := firstRune(s[m[1]:])
			out.WriteString(s[m[1] : m[1]+n])
			last = m[1] + n
			pos = last
			continue
		}
		pos = m[1]
	}
	if last <= len(s) {
		out.WriteString(s[last:])
	}
	return out.String()
}

func firstRune(s string) (rune, int) {
	for i, r := range s {
		if i > 0 {
			return r, i
		}
	}
	return 0, len(s)
}

func (x *rx) group(s string, m []int, g int) string {
	if g < 0 || 2*g+1 >= len(m) || m[2*g] < 0 {
		return ""
	}
	return s[m[2*g]:m[2*g+1]]
}

func (x *rx) expand(out *strings.Builder, repl, s string, m []int) {
	for i := 0; i < len(repl); i++ {
		c := repl[i]
		if c != '$' || i+1 >= len(repl) {
			out.WriteByte(c)
			continue
		}
		switch n := repl[i+1]; {
		case n == '$':
			out.WriteByte('$')
			i++
		case n == '{':
			end := strings.IndexByte(repl[i+2:], '}')
			if end < 0 {
				out.WriteByte(c)
				continue
			}
			name := repl[i+2 : i+2+end]
			i += 2 + end
			if g, err := strconv.Atoi(name); err == nil {
				out.WriteString(x.group(s, m, g))
			} else {
				for g, nm := range x.names {
					if nm == name && nm != "" {
						out.WriteString(x.group(s, m, g))
						break
					}
				}
			}
		case n >= '0' && n <= '9':
			j := i + 1
			for j < len(repl) && repl[j] >= '0' && repl[j] <= '9' {
				j++
			}
			g, _ := strconv.Atoi(repl[i+1 : j])
			out.WriteString(x.group(s, m, g))
			i = j - 1
		default:
			out.WriteByte(c)
		}
	}
}

// quoteMeta escapes every PCRE metacharacter in s.
func quoteMeta(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(`\.+*?()|[]{}^$#-`, s[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

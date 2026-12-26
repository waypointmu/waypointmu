// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"strconv"
	"strings"
)

// Holes: the live parts of a template's strings (docs/design/41-component-system.md section 2).

// part is literal text, or a hole's expression.
type part struct {
	lit string
	x   exprNode
}

// maxHoles bounds the holes of one string: each adds a level to its expression.
const maxHoles = 200

// parseHoles splits a string into text and holes. "{{" and "}}" are literal braces.
func parseHoles(s string) ([]part, error) {
	var out []part
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			out = append(out, part{lit: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c == '{' || c == '}') && i+1 < len(s) && s[i+1] == c {
			lit.WriteByte(c)
			i++
			continue
		}
		if c != '{' {
			lit.WriteByte(c)
			continue
		}
		j, quote := i+1, byte(0)
		for ; j < len(s); j++ {
			switch d := s[j]; {
			case quote != 0 && d == '\\':
				j++
			case quote != 0:
				if d == quote {
					quote = 0
				}
			case d == '\'' || d == '"':
				quote = d
			}
			if quote == 0 && s[j] == '}' {
				break
			}
		}
		if j >= len(s) {
			return nil, fmt.Errorf("ui: %q: a hole is not closed (write {{ for a brace)", s)
		}
		x, err := parseHole(s[i+1 : j])
		if err != nil {
			return nil, err
		}
		flush()
		if len(out) > 2*maxHoles {
			return nil, fmt.Errorf("ui: a string has more than %d holes", maxHoles)
		}
		out = append(out, part{x: x})
		i = j
	}
	flush()
	return out, nil
}

// parseHole reads one hole: an expression, "@gmcp.a.b", or the XML layouts' "@Pkg:path|filter".
func parseHole(src string) (exprNode, error) {
	src = strings.TrimSpace(src)
	if strings.HasPrefix(src, "@") && !strings.HasPrefix(src, "@gmcp.") {
		if pkg, rest, ok := strings.Cut(src[1:], ":"); ok {
			return packageHole(pkg, rest)
		}
	}
	// "@" before a name is optional; inside a string it stays
	var b strings.Builder
	quote := byte(0)
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case quote != 0 && c == '\\' && i+1 < len(src):
			b.WriteByte(c)
			i++
			c = src[i]
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '@':
			continue
		}
		b.WriteByte(c)
	}
	e, err := ParseExpr(b.String())
	if err != nil {
		return nil, err
	}
	return e.root, nil
}

// packageHole is "{@Char.Vitals:hp|default:-}": a GMCP value through the layouts' filters.
func packageHole(pkg, rest string) (exprNode, error) {
	filters := strings.Split(rest, "|")
	name := "gmcp." + pkg
	if filters[0] != "" {
		name += "." + filters[0]
	}
	var x exprNode = nameNode{strings.Split(name, ".")}
	for _, f := range filters[1:] {
		arg := func(v any) []exprNode { return []exprNode{x, litNode{v}} }
		switch {
		case f == "upper" || f == "lower":
			x = callNode{f, []exprNode{x}}
		case f == "%d":
			x = callNode{"fmt", []exprNode{x}}
		case len(f) == 4 && strings.HasPrefix(f, "%.") && f[3] == 'f':
			n, err := strconv.Atoi(f[2:3])
			if err != nil {
				return nil, fmt.Errorf("ui: unknown filter %q", f)
			}
			x = callNode{"fmt", arg(float64(n))}
		case strings.HasPrefix(f, "si:"):
			x = callNode{"si", arg(f[3:])}
		case strings.HasPrefix(f, "default:"):
			x = callNode{"coalesce", arg(f[8:])}
		default:
			return nil, fmt.Errorf("ui: unknown filter %q", f)
		}
	}
	return x, nil
}

// joinParts is the value of a string: its one hole (whatever its type), else the text made of all.
func joinParts(ps []part) exprNode {
	switch {
	case len(ps) == 0:
		return litNode{""}
	case len(ps) == 1 && ps[0].x != nil:
		return ps[0].x
	}
	var out exprNode
	for _, p := range ps {
		var x exprNode = litNode{p.lit}
		if p.x != nil {
			x = callNode{"str", []exprNode{p.x}}
		}
		if out == nil {
			out = x
		} else {
			out = binNode{"+", out, x}
		}
	}
	return fold1(out)
}

// exprNames calls fn with the first segment of every name in x.
func exprNames(x exprNode, fn func(string)) {
	for _, n := range (&Expr{root: x}).Names() {
		fn(n)
	}
}

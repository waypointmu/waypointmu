// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "strings"

// Template is a string with holes, for a resolver that has the data at hand (GMCP+ layouts,
// docs/design/41 section 9) and wants the value now rather than a binding.
type Template struct{ x exprNode }

// ParseHoles reads a string's holes. "{{" and "}}" are literal braces.
func ParseHoles(s string) (*Template, error) {
	ps, err := parseHoles(s)
	if err != nil {
		return nil, err
	}
	return &Template{joinParts(ps)}, nil
}

// ParseTest reads a condition or a list: a hole, or a bare expression.
func ParseTest(s string) (*Template, error) {
	if t := strings.TrimSpace(s); strings.HasPrefix(t, "{") {
		return ParseHoles(t)
	}
	x, err := parseHole(s)
	if err != nil {
		return nil, err
	}
	return &Template{x}, nil
}

// Paths are the names the template reads, each split at its dots.
func (t *Template) Paths() [][]string {
	var out [][]string
	var visit func(exprNode)
	visit = func(n exprNode) {
		switch x := n.(type) {
		case nameNode:
			out = append(out, x.parts)
		case unaryNode:
			visit(x.x)
		case binNode:
			visit(x.a)
			visit(x.b)
		case condNode:
			visit(x.c)
			visit(x.a)
			visit(x.b)
		case callNode:
			for _, a := range x.args {
				visit(a)
			}
		}
	}
	visit(t.x)
	return out
}

// Eval is the value now: the hole's own type when the string is one hole. lookup resolves the
// first segment of a name.
func (t *Template) Eval(lookup func(string) (Value, bool)) Value { return t.x.eval(lookup) }

// Truthy is how a condition reads a value.
func Truthy(v Value) bool { return truthy(v) }

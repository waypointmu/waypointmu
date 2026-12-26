// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	maxSelectorText  = 1024
	maxSelectorParts = 16
	maxSelectorList  = 64
	matchBudget      = 4000 // steps one selector may take against one element
)

type attrSel struct {
	name, val string
	op        byte // 0 present, '=' '~' '|' '^' '$' '*'
}

type pseudo struct {
	name string
	a, b int // nth-child
	not  []compound
}

type compound struct {
	tag, id string
	classes []string
	attrs   []attrSel
	pseudos []pseudo
}

type selector struct {
	parts []compound
	combs []byte // combs[i] joins parts[i-1] and parts[i]: ' ' '>' '+' '~'
	spec  int
	hover bool // the last part says :hover
}

func isNameByte(c byte) bool {
	return c == '-' || c == '_' || c >= 0x80 || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

type selReader struct {
	s string
	i int
}

func (r *selReader) name() string {
	var b strings.Builder
	for r.i < len(r.s) {
		c := r.s[r.i]
		if c == '\\' && r.i+1 < len(r.s) {
			b.WriteByte(r.s[r.i+1])
			r.i += 2
			continue
		}
		if !isNameByte(c) {
			break
		}
		b.WriteByte(c)
		r.i++
	}
	return b.String()
}

func (r *selReader) space() bool {
	start := r.i
	for r.i < len(r.s) && strings.IndexByte(" \t\r\n\f", r.s[r.i]) >= 0 {
		r.i++
	}
	return r.i > start
}

// inside reads to the ")" that closes an already open "(".
func (r *selReader) inside() (string, bool) {
	level, start := 1, r.i
	for ; r.i < len(r.s); r.i++ {
		switch r.s[r.i] {
		case '(':
			level++
		case ')':
			if level--; level == 0 {
				r.i++
				return r.s[start : r.i-1], true
			}
		}
	}
	return "", false
}

var plainPseudos = []string{"root", "first-child", "last-child", "only-child", "empty", "checked", "disabled", "enabled",
	"first-of-type", "last-of-type", "hover", "link"}

// states a tree that is not on a screen never has
var neverPseudos = []string{"active", "focus", "focus-visible", "focus-within", "visited", "target"}

func (r *selReader) compound(nested bool) (c compound, spec int, hover bool, err error) {
	start := r.i
	if r.i < len(r.s) && r.s[r.i] == '*' {
		r.i++
	} else if t := r.name(); t != "" {
		c.tag = strings.ToLower(t)
		spec++
	}
	for r.i < len(r.s) {
		switch r.s[r.i] {
		case '#':
			r.i++
			if c.id = r.name(); c.id == "" {
				return c, 0, false, fmt.Errorf("an id is missing")
			}
			spec += 1 << 16
		case '.':
			r.i++
			n := r.name()
			if n == "" {
				return c, 0, false, fmt.Errorf("a class is missing")
			}
			c.classes = append(c.classes, n)
			spec += 1 << 8
		case '[':
			r.i++
			r.space()
			a := attrSel{name: strings.ToLower(r.name())}
			r.space()
			if a.name == "" {
				return c, 0, false, fmt.Errorf("an attribute name is missing")
			}
			if r.i < len(r.s) && strings.IndexByte("~|^$*", r.s[r.i]) >= 0 {
				a.op = r.s[r.i]
				r.i++
			}
			if r.i < len(r.s) && r.s[r.i] == '=' {
				r.i++
				if a.op == 0 {
					a.op = '='
				}
				r.space()
				if r.i < len(r.s) && (r.s[r.i] == '"' || r.s[r.i] == '\'') {
					q := r.s[r.i]
					end := strings.IndexByte(r.s[r.i+1:], q)
					if end < 0 {
						return c, 0, false, fmt.Errorf("a quote is not closed")
					}
					a.val = r.s[r.i+1 : r.i+1+end]
					r.i += end + 2
				} else {
					a.val = r.name()
				}
				r.space()
				if r.i < len(r.s) && (r.s[r.i] == 'i' || r.s[r.i] == 's') {
					r.i++
					r.space()
				}
			} else if a.op != 0 {
				return c, 0, false, fmt.Errorf("= is missing")
			}
			if r.i >= len(r.s) || r.s[r.i] != ']' {
				return c, 0, false, fmt.Errorf("] is missing")
			}
			r.i++
			c.attrs = append(c.attrs, a)
			spec += 1 << 8
		case ':':
			r.i++
			if r.i < len(r.s) && r.s[r.i] == ':' {
				return c, 0, false, fmt.Errorf("pseudo-elements are not supported")
			}
			p := pseudo{name: strings.ToLower(r.name())}
			switch {
			case p.name == "nth-child" || p.name == "nth-of-type" || p.name == "not":
				if r.i >= len(r.s) || r.s[r.i] != '(' {
					return c, 0, false, fmt.Errorf(":%s needs a value", p.name)
				}
				r.i++
				arg, ok := r.inside()
				if !ok {
					return c, 0, false, fmt.Errorf(") is missing")
				}
				if p.name != "not" {
					if p.a, p.b, ok = nth(arg); !ok {
						return c, 0, false, fmt.Errorf("%q is not a position", arg)
					}
					spec += 1 << 8
					break
				}
				if nested {
					return c, 0, false, fmt.Errorf(":not cannot hold :not")
				}
				most := 0
				for _, one := range strings.Split(arg, ",") {
					sub := &selReader{s: strings.TrimSpace(one)}
					nc, s, _, err := sub.compound(true)
					if err != nil || sub.i < len(sub.s) {
						return c, 0, false, fmt.Errorf(":not takes simple selectors")
					}
					p.not = append(p.not, nc)
					most = max(most, s)
				}
				spec += most
			case slices.Contains(plainPseudos, p.name):
				hover = hover || p.name == "hover"
				spec += 1 << 8
			case slices.Contains(neverPseudos, p.name):
				spec += 1 << 8
			default:
				return c, 0, false, fmt.Errorf(":%s is not supported", p.name)
			}
			c.pseudos = append(c.pseudos, p)
		default:
			if r.i == start {
				return c, 0, false, fmt.Errorf("unexpected %q", r.s[r.i:])
			}
			return c, spec, hover, nil
		}
	}
	if r.i == start {
		return c, 0, false, fmt.Errorf("a selector is empty")
	}
	return c, spec, hover, nil
}

func nth(s string) (a, b int, ok bool) {
	s = strings.ToLower(strings.ReplaceAll(s, " ", ""))
	switch s {
	case "odd":
		return 2, 1, true
	case "even":
		return 2, 0, true
	}
	i := strings.IndexByte(s, 'n')
	if i < 0 {
		v, err := strconv.Atoi(s)
		return 0, v, err == nil
	}
	switch head := s[:i]; head {
	case "", "+":
		a = 1
	case "-":
		a = -1
	default:
		v, err := strconv.Atoi(head)
		if err != nil {
			return 0, 0, false
		}
		a = v
	}
	if tail := s[i+1:]; tail != "" {
		v, err := strconv.Atoi(tail)
		if err != nil {
			return 0, 0, false
		}
		b = v
	}
	return a, b, true
}

func parseSelector(text string) (selector, error) {
	var sel selector
	r := &selReader{s: strings.TrimSpace(text)}
	comb := byte(0)
	for {
		c, spec, hover, err := r.compound(false)
		if err != nil {
			return sel, err
		}
		if sel.hover {
			return sel, fmt.Errorf(":hover is supported on the last part only")
		}
		sel.parts, sel.combs = append(sel.parts, c), append(sel.combs, comb)
		sel.spec += spec
		sel.hover = hover
		if len(sel.parts) > maxSelectorParts {
			return sel, fmt.Errorf("a selector has too many parts")
		}
		spaced := r.space()
		if r.i >= len(r.s) {
			return sel, nil
		}
		switch r.s[r.i] {
		case '>', '+', '~':
			comb = r.s[r.i]
			r.i++
			r.space()
		default:
			if !spaced {
				return sel, fmt.Errorf("unexpected %q", r.s[r.i:])
			}
			comb = ' '
		}
	}
}

// splitList splits at commas outside brackets and quotes.
func splitList(s string, sep byte) []string {
	var out []string
	level, start := 0, 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(' || c == '[':
			level++
		case c == ')' || c == ']':
			level--
		case c == sep && level <= 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// parseSelectors reads a selector list as querySelector takes it.
func parseSelectors(text string) ([]selector, error) {
	if len(text) > maxSelectorText {
		return nil, fmt.Errorf("the selector is longer than %d bytes", maxSelectorText)
	}
	list := splitList(text, ',')
	if len(list) > maxSelectorList {
		return nil, fmt.Errorf("the selector list is too long")
	}
	var out []selector
	for _, one := range list {
		s, err := parseSelector(one)
		if err != nil {
			return nil, fmt.Errorf("%q is not a supported selector: %w", text, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func prevElement(n *node) *node {
	if n.parent == nil {
		return nil
	}
	i := slices.Index(n.parent.kids, n)
	for i--; i >= 0; i-- {
		if n.parent.kids[i].tag != textTag {
			return n.parent.kids[i]
		}
	}
	return nil
}

// position is n's place among its parent's elements, from 1, and how many there are.
func position(n *node, sameTag bool) (at, of int) {
	if n.parent == nil {
		return 1, 1
	}
	for _, k := range n.parent.kids {
		if k.tag == textTag || sameTag && k.tag != n.tag {
			continue
		}
		of++
		if k == n {
			at = of
		}
	}
	return at, of
}

func (c *compound) match(n *node, hover bool) bool {
	if n.tag == textTag || n.tag == fragTag || c.tag != "" && n.tag != c.tag {
		return false
	}
	if c.id != "" && n.get("id") != c.id {
		return false
	}
	if len(c.classes) > 0 {
		have := classes(n)
		for _, x := range c.classes {
			if !slices.Contains(have, x) {
				return false
			}
		}
	}
	for _, a := range c.attrs {
		v, ok := n.attr(a.name)
		if !ok {
			return false
		}
		switch a.op {
		case '=':
			ok = v == a.val
		case '~':
			ok = slices.Contains(strings.Fields(v), a.val)
		case '|':
			ok = v == a.val || strings.HasPrefix(v, a.val+"-")
		case '^':
			ok = a.val != "" && strings.HasPrefix(v, a.val)
		case '$':
			ok = a.val != "" && strings.HasSuffix(v, a.val)
		case '*':
			ok = a.val != "" && strings.Contains(v, a.val)
		}
		if !ok {
			return false
		}
	}
	for _, p := range c.pseudos {
		ok := false
		switch p.name {
		case "root":
			ok = n.tag == bodyTag && n.parent == nil
		case "first-child", "first-of-type":
			at, _ := position(n, p.name == "first-of-type")
			ok = at == 1
		case "last-child", "last-of-type":
			at, of := position(n, p.name == "last-of-type")
			ok = at == of
		case "only-child":
			_, of := position(n, false)
			ok = of == 1
		case "nth-child", "nth-of-type":
			at, _ := position(n, p.name == "nth-of-type")
			if p.a == 0 {
				ok = at == p.b
			} else {
				ok = (at-p.b)%p.a == 0 && (at-p.b)/p.a >= 0
			}
		case "empty":
			ok = true
			for _, k := range n.kids {
				ok = ok && k.tag == textTag && k.text == ""
			}
		case "checked":
			_, checked := n.attr("checked")
			_, selected := n.attr("selected")
			ok = checked || selected
		case "disabled", "enabled":
			_, off := n.attr("disabled")
			ok = off == (p.name == "disabled")
		case "link":
			_, ok = n.attr("href")
		case "hover":
			ok = hover
		case "not":
			ok = true
			for i := range p.not {
				ok = ok && !p.not[i].match(n, false)
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func (s *selector) matchAt(n *node, i int, hover bool, budget *int) bool {
	*budget--
	if *budget < 0 || !s.parts[i].match(n, hover && i == len(s.parts)-1) {
		return false
	}
	if i == 0 {
		return true
	}
	switch s.combs[i] {
	case '>':
		return n.parent != nil && s.matchAt(n.parent, i-1, hover, budget)
	case '+':
		p := prevElement(n)
		return p != nil && s.matchAt(p, i-1, hover, budget)
	case '~':
		for p := prevElement(n); p != nil; p = prevElement(p) {
			if s.matchAt(p, i-1, hover, budget) {
				return true
			}
		}
	default:
		for p := n.parent; p != nil; p = p.parent {
			if s.matchAt(p, i-1, hover, budget) {
				return true
			}
		}
	}
	return false
}

func (s *selector) match(n *node, hover bool) bool {
	budget := matchBudget
	return s.matchAt(n, len(s.parts)-1, hover, &budget)
}

func matchAny(list []selector, n *node) bool {
	for i := range list {
		if list[i].match(n, false) {
			return true
		}
	}
	return false
}

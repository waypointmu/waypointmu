// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Substitution in expressions: how a component's props and an each item's fields reach the holes
// inside them, leaving only names that are live data.

// literals substitutes each name with its value.
func literals(vals map[string]Value) map[string]exprNode {
	out := make(map[string]exprNode, len(vals))
	for k, v := range vals {
		out[k] = litNode{v}
	}
	return out
}

func substExpr(n exprNode, with map[string]exprNode) exprNode {
	switch x := n.(type) {
	case nameNode:
		r, ok := with[x.parts[0]]
		if !ok {
			return x
		}
		if len(x.parts) == 1 {
			return r
		}
		switch base := r.(type) {
		case litNode:
			return litNode{member(base.v, x.parts[1:])}
		case nameNode:
			return nameNode{append(append([]string{}, base.parts...), x.parts[1:]...)}
		}
		return litNode{nil} // a field of a computed value
	case unaryNode:
		return fold1(unaryNode{x.op, substExpr(x.x, with)})
	case binNode:
		return fold1(binNode{x.op, substExpr(x.a, with), substExpr(x.b, with)})
	case condNode:
		return fold1(condNode{substExpr(x.c, with), substExpr(x.a, with), substExpr(x.b, with)})
	case callNode:
		args := make([]exprNode, len(x.args))
		for i, a := range x.args {
			args[i] = substExpr(a, with)
		}
		return fold1(callNode{x.fn, args})
	}
	return n
}

// fold1 evaluates a node whose operands are all literals.
func fold1(n exprNode) exprNode {
	lit := func(ns ...exprNode) bool {
		for _, x := range ns {
			if _, ok := x.(litNode); !ok {
				return false
			}
		}
		return true
	}
	ok := false
	switch x := n.(type) {
	case unaryNode:
		ok = lit(x.x)
	case binNode:
		ok = lit(x.a, x.b)
	case condNode:
		ok = lit(x.c, x.a, x.b)
	case callNode:
		ok = lit(x.args...)
	}
	if !ok {
		return n
	}
	return litNode{n.eval(func(string) (Value, bool) { return nil, false })}
}

// printExpr writes a tree back as source. A list or object literal has no spelling: null.
func printExpr(n exprNode) string {
	switch x := n.(type) {
	case litNode:
		switch v := x.v.(type) {
		case string:
			return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
		case float64:
			s := strconv.FormatFloat(v, 'f', -1, 64)
			if strings.HasPrefix(s, "-") {
				return "(" + s + ")"
			}
			return s
		case bool:
			return strconv.FormatBool(v)
		}
		if x.v != nil { // a list or object (an entry's): there is no spelling but this
			if b, err := json.Marshal(x.v); err == nil {
				return litFunc + "(" + printExpr(litNode{string(b)}) + ")"
			}
		}
		return "null"
	case nameNode:
		return strings.Join(x.parts, ".")
	case unaryNode:
		return x.op + "(" + printExpr(x.x) + ")"
	case binNode:
		return "(" + printExpr(x.a) + " " + x.op + " " + printExpr(x.b) + ")"
	case condNode:
		return "(" + printExpr(x.c) + " ? " + printExpr(x.a) + " : " + printExpr(x.b) + ")"
	case callNode:
		args := make([]string, len(x.args))
		for i, a := range x.args {
			args[i] = printExpr(a)
		}
		return x.fn + "(" + strings.Join(args, ", ") + ")"
	}
	return "null"
}

// pathRoot reports whether a name alone is a plain data path binding.
func pathRoot(parts []string) bool {
	return len(parts) > 1 && (parts[0] == "gmcp" || parts[0] == "var")
}

// setExpr puts an expression on a node's prop: a value when nothing in it is live, a path binding
// when it is one name of the data, else a computed binding.
func setExpr(n *Node, prop string, x exprNode) {
	delete(n.Props, prop)
	delete(n.Bind, prop)
	switch v := x.(type) {
	case litNode:
		setProp(n, prop, fitProp(n.Widget, prop, v.v))
		return
	case nameNode:
		if pathRoot(v.parts) {
			bindProp(n, prop, "@"+strings.Join(v.parts, "."))
			return
		}
	}
	bindProp(n, prop, "="+printExpr(x))
}

func bindProp(n *Node, prop, src string) {
	if n.Bind == nil {
		n.Bind = map[string]string{}
	}
	n.Bind[prop] = src
}

// substNode substitutes names in everything live on one node: bindings, the list of an each, and
// the holes of its commands.
func substNode(n *Node, with map[string]exprNode) {
	for _, prop := range sortedBinds(n) {
		src, computed := strings.CutPrefix(n.Bind[prop], "=")
		if !computed {
			continue
		}
		if e, err := ParseExpr(src); err == nil {
			setExpr(n, prop, substExpr(e.root, with))
		}
	}
	if n.Each != nil {
		if e, err := ParseExpr(n.Each.In); err == nil {
			n.Each.In = printExpr(substExpr(e.root, with))
		}
		// the inner list's own names hide the outer ones
		inner := map[string]exprNode{}
		for k, v := range with {
			if k != n.Each.As && k != "index" && k != "key" && !(n.Each.As == "" && k == "item") {
				inner[k] = v
			}
		}
		for _, b := range n.Each.Body {
			walk(b, nil, func(x, _ *Node) bool { substNode(x, inner); return true })
		}
	}
	for ev, a := range n.On {
		a.Command = substText(a.Command, with)
		a.Callback = substText(a.Callback, with)
		if a.Args != nil {
			args := make(map[string]Value, len(a.Args))
			for k, v := range a.Args {
				if s, ok := v.(string); ok {
					v = substValue(s, with)
				}
				args[k] = v
			}
			a.Args = args
		}
		n.On[ev] = a
	}
}

// maxExprNodes bounds one expression after substitution: a component that reads a prop twice,
// inside another that does the same, would otherwise double at every level.
const maxExprNodes = 2000

var errExprTooBig = errors.New("an expression grows too large (props used many times over in nested components)")

// tooBig reports an expression whose written form is past the limits. It stops at the limit, so a
// shared subtree does not make it slow.
func tooBig(x exprNode) bool {
	nodes, text := maxExprNodes, maxExprText
	var over func(exprNode) bool
	over = func(n exprNode) bool {
		if nodes--; nodes < 0 {
			return true
		}
		switch x := n.(type) {
		case litNode:
			s, ok := x.v.(string)
			if !ok {
				switch x.v.(type) {
				case []Value, map[string]Value:
					b, _ := json.Marshal(x.v)
					s = string(b)
				}
			}
			text -= len(s)
			return text < 0
		case unaryNode:
			return over(x.x)
		case binNode:
			return over(x.a) || over(x.b)
		case condNode:
			return over(x.c) || over(x.a) || over(x.b)
		case callNode:
			return slices.ContainsFunc(x.args, over)
		}
		return false
	}
	return over(x)
}

// substValue fills an argument: one hole keeps the value's type.
func substValue(s string, with map[string]exprNode) Value {
	if len(s) > 2 && s[0] == '{' && s[len(s)-1] == '}' {
		if e, err := ParseExpr(s[1 : len(s)-1]); err == nil {
			if l, ok := substExpr(e.root, with).(litNode); ok {
				if s, ok := l.v.(string); ok {
					return stripControl(s)
				}
				return cloneValue(l.v)
			}
		}
	}
	return substText(s, with)
}

// stripControl keeps data from adding lines or escapes to a command.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// substText fills the holes of a command that only read the substituted names; the others stay as
// written (a row's {id}, an args entry). Control characters never enter a command from data.
func substText(s string, with map[string]exprNode) string {
	if !strings.Contains(s, "{") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			break
		}
		hole := s[i : i+j+1]
		b.WriteString(s[:i])
		s = s[i+j+1:]
		e, err := ParseExpr(hole[1 : len(hole)-1])
		if err == nil {
			if l, ok := substExpr(e.root, with).(litNode); ok {
				b.WriteString(stripControl(Format(l.v)))
				if b.Len() > maxExprText {
					return clipText(b.String())
				}
				continue
			}
		}
		b.WriteString(hole)
		if b.Len() > maxExprText {
			return clipText(b.String())
		}
	}
	b.WriteString(s)
	return b.String()
}

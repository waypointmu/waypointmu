// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Expr is a computed value (docs/design/13-ui-api.md, "Data binding and verbs"): a small
// expression language evaluated natively, never as script code. It has numbers, 'strings',
// true/false/null, names with dotted access (hp, ship.hull), arithmetic (+ - * / %), string
// joining with +, comparisons, && || !, ?: and a few functions: min max round floor ceil abs
// pct(a, b) str upper lower len, and the text formatters fmt(x, n) si(x, 'unit') has(x) coalesce(a, b, ...)
// (see ExprFunctions).
//
// A computed binding is written in a node's Bind map as "=" followed by the expression. Names
// resolve, in order, to the node's "scope" prop (name -> data path, read from the session's
// data), the node's own props, its "vars" prop, then the "vars" prop of each ancestor.
type Expr struct {
	src  string
	root exprNode
}

type exprNode interface {
	eval(lookup func(string) (Value, bool)) Value
}

// ParseExpr parses an expression.
func ParseExpr(s string) (*Expr, error) {
	p := &exprParser{src: s}
	p.next()
	n, err := p.ternary()
	if err == nil {
		err = p.err
	}
	if err != nil {
		return nil, err
	}
	if p.tok.kind != tEOF {
		return nil, fmt.Errorf("ui: expression %q: unexpected %q", s, p.tok.text)
	}
	return &Expr{src: s, root: n}, nil
}

// String returns the source.
func (e *Expr) String() string { return e.src }

// Names returns the first segment of every name the expression reads.
func (e *Expr) Names() []string {
	var out []string
	seen := map[string]bool{}
	var visit func(n exprNode)
	visit = func(n exprNode) {
		switch x := n.(type) {
		case nameNode:
			if !seen[x.parts[0]] {
				seen[x.parts[0]] = true
				out = append(out, x.parts[0])
			}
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
	visit(e.root)
	return out
}

// Eval evaluates the expression. lookup resolves the first segment of a name. A missing name,
// a type mismatch or a division by zero yields nil.
func (e *Expr) Eval(lookup func(string) (Value, bool)) Value { return e.root.eval(lookup) }

// --- lexer ---

type tokKind int

const (
	tEOF tokKind = iota
	tNum
	tStr
	tName
	tOp
)

type token struct {
	kind tokKind
	text string
	num  float64
}

type exprParser struct {
	src string
	pos int
	tok token
	err error

	toks, depth int
}

// An expression is parsed and evaluated by recursion, and a Go stack overflow ends the process:
// its length and its nesting are limited. maxExprText also stops strings doubling without end.
const (
	maxExprTokens = 20_000
	maxExprDepth  = 2000
	maxExprText   = 64 << 10
)

// deeper counts one level of nesting.
func (p *exprParser) deeper() error {
	if p.depth++; p.depth > maxExprDepth {
		return errors.New("ui: expression is nested too deeply")
	}
	return nil
}

func (p *exprParser) next() {
	if p.toks++; p.toks > maxExprTokens {
		p.err = errors.New("ui: expression is too long")
		p.tok = token{kind: tEOF}
		return
	}
	s := p.src
	for p.pos < len(s) && (s[p.pos] == ' ' || s[p.pos] == '\t') {
		p.pos++
	}
	if p.pos >= len(s) {
		p.tok = token{kind: tEOF}
		return
	}
	c := s[p.pos]
	switch {
	case c >= '0' && c <= '9' || c == '.' && p.pos+1 < len(s) && s[p.pos+1] >= '0' && s[p.pos+1] <= '9':
		j := p.pos
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.') {
			j++
		}
		f, err := strconv.ParseFloat(s[p.pos:j], 64)
		if err != nil && p.err == nil {
			p.err = fmt.Errorf("ui: expression %q: bad number %q", s, s[p.pos:j])
		}
		p.tok = token{kind: tNum, text: s[p.pos:j], num: f}
		p.pos = j
	case c == '\'' || c == '"':
		j := p.pos + 1
		var b strings.Builder
		for j < len(s) && s[j] != c {
			if s[j] == '\\' && j+1 < len(s) {
				j++
			}
			b.WriteByte(s[j])
			j++
		}
		if j >= len(s) && p.err == nil {
			p.err = fmt.Errorf("ui: expression %q: unterminated string", s)
		}
		p.tok = token{kind: tStr, text: b.String()}
		p.pos = min(j+1, len(s))
	case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		j := p.pos
		for j < len(s) && (s[j] == '_' || s[j] == '.' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= '0' && s[j] <= '9') {
			j++
		}
		p.tok = token{kind: tName, text: s[p.pos:j]}
		p.pos = j
	default:
		for _, op := range []string{"==", "!=", "<=", ">=", "&&", "||"} {
			if strings.HasPrefix(s[p.pos:], op) {
				p.tok = token{kind: tOp, text: op}
				p.pos += 2
				return
			}
		}
		p.tok = token{kind: tOp, text: string(c)}
		p.pos++
	}
}

func (p *exprParser) is(op string) bool { return p.tok.kind == tOp && p.tok.text == op }

func (p *exprParser) ternary() (exprNode, error) {
	if err := p.deeper(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	c, err := p.binary(0)
	if err != nil {
		return nil, err
	}
	if !p.is("?") {
		return c, nil
	}
	p.next()
	a, err := p.ternary()
	if err != nil {
		return nil, err
	}
	if !p.is(":") {
		return nil, fmt.Errorf("ui: expression %q: expected ':'", p.src)
	}
	p.next()
	b, err := p.ternary()
	if err != nil {
		return nil, err
	}
	return condNode{c, a, b}, nil
}

var precedence = [][]string{{"||"}, {"&&"}, {"==", "!="}, {"<", "<=", ">", ">="}, {"+", "-"}, {"*", "/", "%"}}

func (p *exprParser) binary(level int) (exprNode, error) {
	if level == len(precedence) {
		return p.unary()
	}
	a, err := p.binary(level + 1)
	if err != nil {
		return nil, err
	}
	for {
		op := ""
		for _, o := range precedence[level] {
			if p.is(o) {
				op = o
			}
		}
		if op == "" {
			return a, nil
		}
		p.next()
		b, err := p.binary(level + 1)
		if err != nil {
			return nil, err
		}
		a = binNode{op, a, b}
	}
}

func (p *exprParser) unary() (exprNode, error) {
	if p.is("!") || p.is("-") {
		op := p.tok.text
		p.next()
		if err := p.deeper(); err != nil {
			return nil, err
		}
		defer func() { p.depth-- }()
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return unaryNode{op, x}, nil
	}
	return p.primary()
}

func (p *exprParser) primary() (exprNode, error) {
	if p.err != nil {
		return nil, p.err
	}
	t := p.tok
	switch {
	case t.kind == tNum:
		p.next()
		return litNode{t.num}, nil
	case t.kind == tStr:
		p.next()
		return litNode{t.text}, nil
	case t.kind == tName:
		p.next()
		switch t.text {
		case "true":
			return litNode{true}, nil
		case "false":
			return litNode{false}, nil
		case "null":
			return litNode{nil}, nil
		}
		if t.text == litFunc && p.is("(") {
			return p.literal()
		}
		if p.is("(") {
			if _, ok := exprFuncs[t.text]; !ok {
				return nil, fmt.Errorf("ui: expression %q: unknown function %s", p.src, t.text)
			}
			p.next()
			var args []exprNode
			for !p.is(")") {
				a, err := p.ternary()
				if err != nil {
					return nil, err
				}
				args = append(args, a)
				if p.is(",") {
					p.next()
				} else if !p.is(")") {
					return nil, fmt.Errorf("ui: expression %q: expected ',' or ')'", p.src)
				}
			}
			p.next()
			return callNode{t.text, args}, nil
		}
		return nameNode{strings.Split(t.text, ".")}, nil
	case p.is("("):
		p.next()
		n, err := p.ternary()
		if err != nil {
			return nil, err
		}
		if !p.is(")") {
			return nil, fmt.Errorf("ui: expression %q: expected ')'", p.src)
		}
		p.next()
		return n, nil
	}
	return nil, fmt.Errorf("ui: expression %q: unexpected %q", p.src, t.text)
}

// litFunc spells a list or object written into an expression (printExpr): litFunc("<JSON>"). It
// is read as the value, so it is not a function a script can ask for.
const litFunc = "__lit"

func (p *exprParser) literal() (exprNode, error) {
	p.next() // "("
	var v Value
	if p.tok.kind != tStr || json.Unmarshal([]byte(p.tok.text), &v) != nil {
		return nil, fmt.Errorf("ui: expression %q: bad literal", p.src)
	}
	p.next()
	if !p.is(")") {
		return nil, fmt.Errorf("ui: expression %q: expected ')'", p.src)
	}
	p.next()
	return litNode{v}, nil
}

// --- evaluation ---

type litNode struct{ v Value }
type nameNode struct{ parts []string }
type unaryNode struct {
	op string
	x  exprNode
}
type binNode struct {
	op   string
	a, b exprNode
}
type condNode struct{ c, a, b exprNode }
type callNode struct {
	fn   string
	args []exprNode
}

func (n litNode) eval(func(string) (Value, bool)) Value { return n.v }

func (n nameNode) eval(lookup func(string) (Value, bool)) Value {
	v, ok := lookup(n.parts[0])
	if !ok {
		return nil
	}
	return member(v, n.parts[1:])
}

// member walks maps by key and lists by index.
func member(v Value, keys []string) Value {
	for _, k := range keys {
		switch x := v.(type) {
		case map[string]Value:
			v = x[k]
		case []Value:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func (n unaryNode) eval(l func(string) (Value, bool)) Value {
	v := n.x.eval(l)
	if n.op == "!" {
		return !truthy(v)
	}
	f, ok := num(v)
	if !ok {
		return nil
	}
	return -f
}

func (n condNode) eval(l func(string) (Value, bool)) Value {
	if truthy(n.c.eval(l)) {
		return n.a.eval(l)
	}
	return n.b.eval(l)
}

func (n binNode) eval(l func(string) (Value, bool)) Value {
	switch n.op {
	case "&&":
		return truthy(n.a.eval(l)) && truthy(n.b.eval(l))
	case "||":
		a := n.a.eval(l)
		if truthy(a) {
			return a
		}
		return n.b.eval(l)
	}
	a, b := n.a.eval(l), n.b.eval(l)
	switch n.op {
	case "==":
		return equal(a, b)
	case "!=":
		return !equal(a, b)
	case "+":
		_, as := a.(string)
		_, bs := b.(string)
		if as || bs {
			return clipText(Format(a) + Format(b))
		}
	}
	x, ok1 := num(a)
	y, ok2 := num(b)
	if !ok1 || !ok2 {
		if sa, ok := a.(string); ok {
			if sb, ok := b.(string); ok {
				switch n.op {
				case "<":
					return sa < sb
				case "<=":
					return sa <= sb
				case ">":
					return sa > sb
				case ">=":
					return sa >= sb
				}
			}
		}
		return nil
	}
	switch n.op {
	case "+":
		return x + y
	case "-":
		return x - y
	case "*":
		return x * y
	case "/":
		if y == 0 {
			return nil
		}
		return x / y
	case "%":
		if y == 0 {
			return nil
		}
		return math.Mod(x, y)
	case "<":
		return x < y
	case "<=":
		return x <= y
	case ">":
		return x > y
	case ">=":
		return x >= y
	}
	return nil
}

// clipText cuts s to maxExprText bytes, on a character.
func clipText(s string) string {
	if len(s) <= maxExprText {
		return s
	}
	n := maxExprText
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

var exprFuncs = map[string]func([]Value) Value{
	"min": func(a []Value) Value { return fold(a, math.Min) },
	"max": func(a []Value) Value { return fold(a, math.Max) },
	"round": func(a []Value) Value {
		f, ok := arg(a, 0)
		if !ok {
			return nil
		}
		d, _ := arg(a, 1)
		p := math.Pow(10, d)
		return math.Round(f*p) / p
	},
	"floor": func(a []Value) Value { return mathFn(a, math.Floor) },
	"ceil":  func(a []Value) Value { return mathFn(a, math.Ceil) },
	"abs":   func(a []Value) Value { return mathFn(a, math.Abs) },
	"pct": func(a []Value) Value {
		x, ok1 := arg(a, 0)
		y, ok2 := arg(a, 1)
		if !ok1 || !ok2 || y == 0 {
			return nil
		}
		return math.Round(x / y * 100)
	},
	"str": func(a []Value) Value {
		if len(a) == 0 {
			return ""
		}
		return Format(a[0])
	},
	"upper": func(a []Value) Value {
		if len(a) == 0 {
			return ""
		}
		return strings.ToUpper(Format(a[0]))
	},
	"lower": func(a []Value) Value {
		if len(a) == 0 {
			return ""
		}
		return strings.ToLower(Format(a[0]))
	},
	"fmt":      fnFmt,
	"si":       fnSI,
	"has":      fnHas,
	"coalesce": fnCoalesce,
	"len": func(a []Value) Value {
		if len(a) == 0 {
			return 0.0
		}
		switch x := a[0].(type) {
		case string:
			return float64(len([]rune(x)))
		case []Value:
			return float64(len(x))
		case map[string]Value:
			return float64(len(x))
		}
		return 0.0
	},
}

func (n callNode) eval(l func(string) (Value, bool)) Value {
	args := make([]Value, len(n.args))
	for i, a := range n.args {
		args[i] = a.eval(l)
	}
	return exprFuncs[n.fn](args)
}

func arg(a []Value, i int) (float64, bool) {
	if i >= len(a) {
		return 0, false
	}
	return num(a[i])
}

func mathFn(a []Value, f func(float64) float64) Value {
	x, ok := arg(a, 0)
	if !ok {
		return nil
	}
	return f(x)
}

func fold(a []Value, f func(x, y float64) float64) Value {
	if len(a) == 0 {
		return nil
	}
	acc, ok := num(a[0])
	if !ok {
		return nil
	}
	for _, v := range a[1:] {
		x, ok := num(v)
		if !ok {
			return nil
		}
		acc = f(acc, x)
	}
	return acc
}

func num(v Value) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func truthy(v Value) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	}
	return true
}

func equal(a, b Value) bool {
	if x, ok := num(a); ok {
		if y, ok := num(b); ok {
			_, as := a.(string)
			_, bs := b.(string)
			if as == bs {
				return x == y
			}
		}
	}
	return Format(a) == Format(b) && (a == nil) == (b == nil)
}

// Format renders a value as text: integers without a decimal point, nil as "".
func Format(v Value) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
		return strconv.FormatFloat(x, 'g', 6, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return fmt.Sprint(v)
}

// ExprFunctions lists the functions of the native expression language, sorted. A host that lets a script
// ask which functions exist (cairn reads wpmu.ui._raw.expr.functions) reports this list.
func ExprFunctions() []string {
	out := make([]string, 0, len(exprFuncs))
	for name := range exprFuncs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// finite parses v as a finite number: a number, a numeric string or a bool-free value. Text such as "NaN",
// "Inf" or "abc" is not a number here, and nor is a bool (it formats as "true"/"false").
func finite(v Value) (float64, bool) {
	if _, isBool := v.(bool); isBool {
		return 0, false
	}
	f, ok := num(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// fmt(x, n): x with n decimals (default 0, at most 20). n = 0 rounds half away from zero, n > 0 formats as
// strconv does ('f'). A missing or empty x is "", and anything that is not a number is returned as text.
func fnFmt(a []Value) Value {
	if len(a) == 0 || a[0] == nil {
		return ""
	}
	x, ok := finite(a[0])
	if !ok {
		return Format(a[0])
	}
	n := 0
	if d, ok := arg(a, 1); ok && d > 0 {
		n = int(math.Min(d, 20))
	}
	if n == 0 {
		if r := math.Round(x); math.Abs(r) < 9e18 {
			return strconv.FormatInt(int64(r), 10)
		}
	}
	return strconv.FormatFloat(x, 'f', n, 64)
}

var siPrefixes = []string{"", "k", "M", "G", "T", "P"}

// si(x, 'unit'): x scaled by powers of 1000 up to P, with one decimal (a trailing .0 dropped), then a space,
// the prefix and the unit: si(6.4e9, 'W') is "6.4 GW" and si(150, 'W') is "150 W". The prefix is chosen after
// rounding: si(999.96, 'W') is "1 kW". Not numeric: the text.
func fnSI(a []Value) Value {
	if len(a) == 0 || a[0] == nil {
		return ""
	}
	x, ok := finite(a[0])
	if !ok {
		return Format(a[0])
	}
	unit := ""
	if len(a) > 1 {
		unit = Format(a[1])
	}
	neg := x < 0
	x = math.Abs(x)
	i := 0
	s := strconv.FormatFloat(x, 'f', 1, 64)
	for i < len(siPrefixes)-1 {
		if r, _ := strconv.ParseFloat(s, 64); r < 1000 {
			break
		}
		x /= 1000
		i++
		s = strconv.FormatFloat(x, 'f', 1, 64)
	}
	s = strings.TrimSuffix(s, ".0")
	if neg {
		s = "-" + s
	}
	return s + " " + siPrefixes[i] + unit
}

// has(x): false for null, "", an empty list or an empty map; true for everything else (0 and false included).
func fnHas(a []Value) Value {
	if len(a) == 0 {
		return false
	}
	switch x := a[0].(type) {
	case nil:
		return false
	case string:
		return x != ""
	case []Value:
		return len(x) > 0
	case map[string]Value:
		return len(x) > 0
	}
	return true
}

// coalesce(a, b, ...): the first argument that is not null.
func fnCoalesce(a []Value) Value {
	for _, v := range a {
		if v != nil {
			return v
		}
	}
	return nil
}

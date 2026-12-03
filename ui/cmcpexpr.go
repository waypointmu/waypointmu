// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// CMCPExpr is an expression of CMCP's layout-pack language (cmcp spec 06, section 6.8): a total
// language with data refs (@Package.Name:path), locals ($ui, $ctx, $row, $value, $index), null
// propagation, strict booleans and a fixed function set. It is the dialect of a binding written
// "=cmcp:<expr>" in a node's Bind map; the built-in cmcp-0.2 extension writes those for layout
// packs, so pack bindings are evaluated natively with no script per value.
//
// Refs read the session's "cmcp" data root (one document per package). Locals resolve through
// the node's "scope" prop ("$ui" -> a data path), then its own props and the "vars" of its
// ancestors, like a computed binding's names.
type CMCPExpr struct {
	src  string
	root cnode
}

// CMCPEnv supplies what an expression reads: Ref returns a package's current document (nil when
// absent), Local returns a local by name without the "$".
type CMCPEnv struct {
	Ref   func(pkg string) Value
	Local func(name string) (Value, bool)
}

// Limits of the language (06 6.8).
const (
	CMCPExprMaxLen   = 512
	CMCPExprMaxDepth = 16
)

var cmcpFuncs = map[string]bool{"min": true, "max": true, "clamp": true, "round": true, "floor": true,
	"ceil": true, "abs": true, "pct": true, "fmt": true, "si": true, "upper": true, "lower": true,
	"len": true, "has": true, "coalesce": true, "get": true}

// ParseCMCPExpr parses an expression; any error means the pack that holds it is invalid.
func ParseCMCPExpr(s string) (*CMCPExpr, error) {
	toks, err := cmcpTokenize(s)
	if err != nil {
		return nil, fmt.Errorf("cmcp expression %q: %w", s, err)
	}
	p := &cparser{t: toks}
	n, err := p.ternary()
	if err == nil && p.i < len(p.t) {
		err = fmt.Errorf("trailing %q", p.t[p.i].v)
	}
	if err != nil {
		return nil, fmt.Errorf("cmcp expression %q: %w", s, err)
	}
	return &CMCPExpr{src: s, root: n}, nil
}

// String returns the source.
func (e *CMCPExpr) String() string { return e.src }

// Eval evaluates the expression. It never fails: anything undefined is null.
func (e *CMCPExpr) Eval(env CMCPEnv) Value { return e.root.eval(env) }

// --- lexer (the reference model's token classes) ---

type ctok struct {
	k string // num str at loc id op
	v string
}

func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }
func isLower(c byte) bool { return c >= 'a' && c <= 'z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isIDc(c byte) bool   { return c == '_' || isUpper(c) || isLower(c) || isDigit(c) }

func cmcpTokenize(s string) ([]ctok, error) {
	if len(s) > CMCPExprMaxLen {
		return nil, fmt.Errorf("too long (%d > %d)", len(s), CMCPExprMaxLen)
	}
	var out []ctok
	i := 0
	for {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
			i++
		}
		if i >= len(s) {
			return out, nil
		}
		c := s[i]
		switch {
		case isDigit(c):
			j := i
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			if j+1 < len(s) && s[j] == '.' && isDigit(s[j+1]) {
				j++
				for j < len(s) && isDigit(s[j]) {
					j++
				}
			}
			if j < len(s) && (s[j] == 'e' || s[j] == 'E') {
				k := j + 1
				if k < len(s) && (s[k] == '+' || s[k] == '-') {
					k++
				}
				if k < len(s) && isDigit(s[k]) {
					for k < len(s) && isDigit(s[k]) {
						k++
					}
					j = k
				}
			}
			out = append(out, ctok{"num", s[i:j]})
			i = j
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) {
				return nil, fmt.Errorf("unterminated string")
			}
			out = append(out, ctok{"str", s[i : j+1]})
			i = j + 1
		case c == '@':
			// @ Upper{lower|digit} ( . Upper{lower|digit} )* :
			j := i + 1
			seg := func() bool {
				if j >= len(s) || !isUpper(s[j]) {
					return false
				}
				j++
				for j < len(s) && (isLower(s[j]) || isDigit(s[j])) {
					j++
				}
				return true
			}
			if !seg() {
				return nil, fmt.Errorf("bad ref at %d", i)
			}
			for j < len(s) && s[j] == '.' {
				j++
				if !seg() {
					return nil, fmt.Errorf("bad ref at %d", i)
				}
			}
			if j >= len(s) || s[j] != ':' {
				return nil, fmt.Errorf("bad ref at %d", i)
			}
			out = append(out, ctok{"at", s[i : j+1]})
			i = j + 1
		case c == '$':
			j := i + 1
			if j >= len(s) || !isLower(s[j]) {
				return nil, fmt.Errorf("bad local at %d", i)
			}
			for j < len(s) && (isLower(s[j]) || isDigit(s[j]) || s[j] == '_') {
				j++
			}
			out = append(out, ctok{"loc", s[i:j]})
			i = j
		case c == '_' || isUpper(c) || isLower(c):
			j := i
			for j < len(s) && isIDc(s[j]) {
				j++
			}
			out = append(out, ctok{"id", s[i:j]})
			i = j
		default:
			two := ""
			if i+1 < len(s) {
				two = s[i : i+2]
			}
			switch two {
			case "||", "&&", "==", "!=", "<=", ">=":
				out = append(out, ctok{"op", two})
				i += 2
				continue
			}
			if strings.IndexByte("-+*/%<>!?:().,[]", c) < 0 {
				return nil, fmt.Errorf("bad token %q", string(c))
			}
			out = append(out, ctok{"op", string(c)})
			i++
		}
	}
}

// --- parser ---

type cparser struct {
	t     []ctok
	i     int
	depth int
}

func (p *cparser) peek() ctok {
	if p.i < len(p.t) {
		return p.t[p.i]
	}
	return ctok{"end", ""}
}

func (p *cparser) take() ctok { t := p.peek(); p.i++; return t }

func (p *cparser) isOp(v string) bool { t := p.peek(); return t.k == "op" && t.v == v }

func (p *cparser) expect(v string) error {
	if t := p.take(); t.v != v {
		return fmt.Errorf("expected %q", v)
	}
	return nil
}

func (p *cparser) enter() error {
	p.depth++
	if p.depth > CMCPExprMaxDepth {
		return fmt.Errorf("too deep")
	}
	return nil
}

func (p *cparser) ternary() (cnode, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	c, err := p.bin(0)
	if err != nil {
		return nil, err
	}
	if !p.isOp("?") {
		return c, nil
	}
	p.take()
	a, err := p.ternary()
	if err != nil {
		return nil, err
	}
	if err := p.expect(":"); err != nil {
		return nil, err
	}
	b, err := p.ternary()
	if err != nil {
		return nil, err
	}
	return cCond{c, a, b}, nil
}

var cprec = [][]string{{"||"}, {"&&"}, {"==", "!="}, {"<", "<=", ">", ">="}, {"+", "-"}, {"*", "/", "%"}}

func (p *cparser) bin(level int) (cnode, error) {
	if level == len(cprec) {
		return p.unary()
	}
	a, err := p.bin(level + 1)
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		op := ""
		if t.k == "op" {
			for _, o := range cprec[level] {
				if t.v == o {
					op = o
				}
			}
		}
		if op == "" {
			return a, nil
		}
		p.take()
		b, err := p.bin(level + 1)
		if err != nil {
			return nil, err
		}
		a = cBin{op, a, b}
	}
}

func (p *cparser) unary() (cnode, error) {
	if p.isOp("!") || p.isOp("-") {
		op := p.take().v
		if err := p.enter(); err != nil {
			return nil, err
		}
		x, err := p.unary()
		p.depth--
		if err != nil {
			return nil, err
		}
		return cUnary{op, x}, nil
	}
	return p.primary()
}

func (p *cparser) path() ([]Value, error) {
	var segs []Value
	for {
		switch {
		case p.isOp("."):
			p.take()
			t := p.take()
			if t.k != "id" && t.k != "num" || t.k == "num" && strings.ContainsAny(t.v, ".eE") {
				return nil, fmt.Errorf("bad path")
			}
			segs = append(segs, t.v)
		case p.isOp("["):
			p.take()
			t := p.take()
			switch t.k {
			case "num":
				f, _ := strconv.ParseFloat(t.v, 64)
				segs = append(segs, strconv.Itoa(int(f)))
			case "str":
				segs = append(segs, cunquote(t.v))
			default:
				return nil, fmt.Errorf("bad path")
			}
			if err := p.expect("]"); err != nil {
				return nil, err
			}
		default:
			return segs, nil
		}
	}
}

func (p *cparser) primary() (cnode, error) {
	t := p.take()
	switch t.k {
	case "num":
		f, err := strconv.ParseFloat(t.v, 64)
		if err != nil {
			return nil, fmt.Errorf("bad number %q", t.v)
		}
		return cLit{f}, nil
	case "str":
		return cLit{cunquote(t.v)}, nil
	case "at":
		first := p.take()
		if first.k != "id" {
			return nil, fmt.Errorf("bad ref")
		}
		rest, err := p.path()
		if err != nil {
			return nil, err
		}
		return cRef{pkg: t.v[1 : len(t.v)-1], path: append([]Value{first.v}, rest...)}, nil
	case "loc":
		path, err := p.path()
		if err != nil {
			return nil, err
		}
		return cLoc{name: t.v[1:], path: path}, nil
	case "id":
		switch t.v {
		case "true":
			return cLit{true}, nil
		case "false":
			return cLit{false}, nil
		case "null":
			return cLit{nil}, nil
		}
		if !cmcpFuncs[t.v] {
			return nil, fmt.Errorf("unknown function %s", t.v)
		}
		if err := p.expect("("); err != nil {
			return nil, err
		}
		var args []cnode
		if !p.isOp(")") {
			for {
				a, err := p.ternary()
				if err != nil {
					return nil, err
				}
				args = append(args, a)
				if p.isOp(",") {
					p.take()
					continue
				}
				break
			}
		}
		if err := p.expect(")"); err != nil {
			return nil, err
		}
		return cCall{t.v, args}, nil
	case "op":
		if t.v == "(" {
			if err := p.enter(); err != nil {
				return nil, err
			}
			n, err := p.ternary()
			p.depth--
			if err != nil {
				return nil, err
			}
			if err := p.expect(")"); err != nil {
				return nil, err
			}
			return n, nil
		}
	}
	return nil, fmt.Errorf("unexpected %q", t.v)
}

func cunquote(s string) string {
	body := s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' && i+1 < len(body) {
			i++
		}
		b.WriteByte(body[i])
	}
	return b.String()
}

// --- evaluation (the reference model's rules) ---

type cnode interface{ eval(CMCPEnv) Value }

type cLit struct{ v Value }
type cRef struct {
	pkg  string
	path []Value
}
type cLoc struct {
	name string
	path []Value
}
type cUnary struct {
	op string
	x  cnode
}
type cBin struct {
	op   string
	a, b cnode
}
type cCond struct{ c, a, b cnode }
type cCall struct {
	fn   string
	args []cnode
}

func (n cLit) eval(CMCPEnv) Value { return n.v }

func (n cRef) eval(e CMCPEnv) Value {
	if e.Ref == nil {
		return nil
	}
	return cget(e.Ref(n.pkg), n.path)
}

func (n cLoc) eval(e CMCPEnv) Value {
	if e.Local == nil {
		return nil
	}
	v, ok := e.Local(n.name)
	if !ok {
		return nil
	}
	return cget(v, n.path)
}

func cget(v Value, path []Value) Value {
	for _, s := range path {
		key := fmt.Sprint(s)
		switch x := v.(type) {
		case map[string]Value:
			v = x[key]
		case []Value:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
		if v == nil {
			return nil
		}
	}
	return v
}

func cnum(v Value) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}

func (n cUnary) eval(e CMCPEnv) Value {
	v := n.x.eval(e)
	if n.op == "!" {
		if b, ok := v.(bool); ok {
			return !b
		}
		return nil
	}
	if f, ok := cnum(v); ok {
		return -f
	}
	return nil
}

func (n cCond) eval(e CMCPEnv) Value {
	if n.c.eval(e) == true {
		return n.a.eval(e)
	}
	return n.b.eval(e)
}

func (n cBin) eval(e CMCPEnv) Value {
	switch n.op {
	case "&&":
		if n.a.eval(e) != true {
			return false
		}
		return n.b.eval(e) == true
	case "||":
		if n.a.eval(e) == true {
			return true
		}
		return n.b.eval(e) == true
	}
	a, b := n.a.eval(e), n.b.eval(e)
	switch n.op {
	case "==":
		return ceq(a, b)
	case "!=":
		return !ceq(a, b)
	}
	as, aStr := a.(string)
	bs, bStr := b.(string)
	if n.op == "+" && (aStr || bStr) && a != nil && b != nil {
		return ctostr(a) + ctostr(b)
	}
	af, aNum := cnum(a)
	bf, bNum := cnum(b)
	switch n.op {
	case "<", "<=", ">", ">=":
		switch {
		case aNum && bNum:
			return ccmp(n.op, af < bf, af == bf)
		case aStr && bStr:
			return ccmp(n.op, as < bs, as == bs)
		}
		return false
	}
	if !aNum || !bNum {
		return nil
	}
	switch n.op {
	case "+":
		return af + bf
	case "-":
		return af - bf
	case "*":
		return af * bf
	}
	if bf == 0 {
		return nil
	}
	if n.op == "/" {
		return af / bf
	}
	return math.Mod(af, bf)
}

func ccmp(op string, lt, eq bool) bool {
	switch op {
	case "<":
		return lt
	case "<=":
		return lt || eq
	case ">":
		return !lt && !eq
	}
	return !lt
}

func ceq(a, b Value) bool {
	_, ab := a.(bool)
	_, bb := b.(bool)
	if ab != bb {
		return false
	}
	af, aNum := cnum(a)
	bf, bNum := cnum(b)
	if aNum && bNum {
		return af == bf
	}
	if aNum || bNum {
		return false
	}
	return reflect.DeepEqual(a, b)
}

func ctostr(v Value) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func (n cCall) eval(e CMCPEnv) Value {
	a := make([]Value, len(n.args))
	for i, x := range n.args {
		a[i] = x.eval(e)
	}
	return ccall(n.fn, a)
}

func ccall(name string, a []Value) Value {
	nums := func(n int) ([]float64, bool) {
		if len(a) < n {
			return nil, false
		}
		out := make([]float64, len(a))
		for i, v := range a {
			f, ok := cnum(v)
			if !ok {
				return nil, false
			}
			out[i] = f
		}
		return out, true
	}
	switch name {
	case "min", "max":
		xs, ok := nums(1)
		if !ok {
			return nil
		}
		r := xs[0]
		for _, x := range xs[1:] {
			if name == "min" && x < r || name == "max" && x > r {
				r = x
			}
		}
		return r
	case "clamp":
		if len(a) != 3 {
			return nil
		}
		xs, ok := nums(3)
		if !ok {
			return nil
		}
		return math.Max(xs[1], math.Min(xs[2], xs[0]))
	case "round":
		if len(a) < 1 || len(a) > 2 {
			return nil
		}
		xs, ok := nums(1)
		if !ok {
			return nil
		}
		d := 0
		if len(xs) > 1 {
			d = int(xs[1])
		}
		f, _ := strconv.ParseFloat(fmtFixed(xs[0], d), 64)
		return f
	case "floor", "ceil", "abs":
		if len(a) != 1 {
			return nil
		}
		x, ok := cnum(a[0])
		if !ok {
			return nil
		}
		switch name {
		case "floor":
			return math.Floor(x)
		case "ceil":
			return math.Ceil(x)
		}
		return math.Abs(x)
	case "pct":
		if len(a) != 2 {
			return nil
		}
		xs, ok := nums(2)
		if !ok || xs[1] == 0 {
			return nil
		}
		return 100 * xs[0] / xs[1]
	case "fmt":
		if len(a) != 2 {
			return nil
		}
		xs, ok := nums(2)
		if !ok {
			return nil
		}
		return fmtFixed(xs[0], int(xs[1]))
	case "si":
		if len(a) != 2 {
			return nil
		}
		x, ok := cnum(a[0])
		u, uok := a[1].(string)
		if !ok || !uok {
			return nil
		}
		return siFormat(x, u)
	case "upper", "lower":
		if len(a) != 1 {
			return nil
		}
		s, ok := a[0].(string)
		if !ok {
			return nil
		}
		if name == "upper" {
			return strings.ToUpper(s)
		}
		return strings.ToLower(s)
	case "len":
		if len(a) != 1 {
			return nil
		}
		switch x := a[0].(type) {
		case string:
			return float64(len([]rune(x)))
		case []Value:
			return float64(len(x))
		case map[string]Value:
			return float64(len(x))
		}
		return nil
	case "get":
		if len(a) != 2 {
			return nil
		}
		key := ""
		switch k := a[1].(type) {
		case string:
			key = k
		case float64:
			if k != math.Trunc(k) {
				return nil
			}
			key = strconv.FormatInt(int64(k), 10)
		default:
			return nil
		}
		return cget(a[0], []Value{key})
	case "has":
		return len(a) == 1 && a[0] != nil
	case "coalesce":
		for _, x := range a {
			if x != nil {
				return x
			}
		}
		return nil
	}
	return nil
}

// fmtFixed formats x with d decimals, rounding half away from zero on the decimal digits of x as
// written (806.15 -> "806.2"), as the reference model does with Decimal(repr(x)).
func fmtFixed(x float64, d int) string {
	if d < 0 {
		d = 0
	}
	s := strconv.FormatFloat(math.Abs(x), 'f', -1, 64)
	ip, fp, _ := strings.Cut(s, ".")
	for len(fp) <= d {
		fp += "0"
	}
	keep := []byte(ip + fp[:d])
	if fp[d] >= '5' {
		i := len(keep) - 1
		for ; i >= 0; i-- {
			if keep[i] == '9' {
				keep[i] = '0'
				continue
			}
			keep[i]++
			break
		}
		if i < 0 {
			keep = append([]byte{'1'}, keep...)
		}
	}
	intLen := len(keep) - d
	out := string(keep[:intLen])
	if d > 0 {
		out += "." + string(keep[intLen:])
	}
	if x < 0 && strings.Trim(out, "0.") != "" {
		out = "-" + out
	}
	return out
}

var siPrefix = []struct {
	scale float64
	p     string
}{{1e15, "P"}, {1e12, "T"}, {1e9, "G"}, {1e6, "M"}, {1e3, "k"}, {1, ""}}

// sig3 rounds a positive x to three significant digits (half up) and returns it as text without
// trailing zeros.
func sig3(x float64) (string, float64) {
	exp := int(math.Floor(math.Log10(x)))
	d := 2 - exp
	if d < 0 {
		d = 0
	}
	s := fmtFixed(x, d)
	if d == 0 && exp > 2 { // more than three integer digits: keep three significant ones
		p := math.Pow(10, float64(exp-2))
		v := math.Floor(x/p+0.5) * p
		s = strconv.FormatFloat(v, 'f', -1, 64)
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	f, _ := strconv.ParseFloat(s, 64)
	return s, f
}

func siFormat(x float64, unit string) string {
	if x == 0 {
		return "0 " + unit
	}
	sign := ""
	if x < 0 {
		sign = "-"
	}
	a := math.Abs(x)
	idx := len(siPrefix) - 1
	for i, sp := range siPrefix {
		if a >= sp.scale {
			idx = i
			break
		}
	}
	s, f := sig3(a / siPrefix[idx].scale)
	if f >= 1000 && idx > 0 {
		idx--
		s, _ = sig3(a / siPrefix[idx].scale)
	}
	return sign + s + " " + siPrefix[idx].p + unit
}

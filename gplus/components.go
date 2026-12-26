// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"

	"github.com/waypointmu/waypointmu/ui"
)

// The component system in GMCP+ layouts (docs/design/41-component-system.md section 9):
// components, "if", "each" and holes are expanded to plain nodes before a screen is resolved,
// with the data of that moment. Only a layout whose alternative requires "components" is read so.

// The requires tokens of the component system.
const (
	ComponentsFeature = "components"
	FlexFeature       = "flex"
)

const (
	maxEach  = 500
	maxInner = 16 // components inside components
)

// flexProps are the common properties a layout that requires "flex" also has.
var flexProps = map[string]propKind{"grow": numberProp, "shrink": numberProp, "basis": textProp,
	"justify": textProp, "align": textProp, "align-self": textProp, "wrap": boolProp}

// literalAttrs take no holes: they name code or choose what is drawn.
var literalAttrs = []string{"on-change", "fallback", "key", "region"}

type gpComponent struct {
	props map[string]*string // name -> default
	body  []gmcpplus.Node
}

type expander struct {
	b     *builder
	sc    *scope
	comps map[string]gpComponent
	count int
}

// env is what a place in a layout can read.
type env struct {
	vars   map[string]any // component props and each entries
	suffix string         // makes the ids of an each entry its own
	slots  map[string][]gmcpplus.Node
	caller *env
	depth  int
}

// expandComponents turns a screen's nodes into plain ones.
func (b *builder) expandComponents(root []gmcpplus.Node, sc *scope) []gmcpplus.Node {
	x := &expander{b: b, sc: sc, comps: map[string]gpComponent{}}
	return x.list(x.define(root), &env{})
}

// define takes the <component> elements out of a list, wherever they are.
func (x *expander) define(list []gmcpplus.Node) []gmcpplus.Node {
	var out []gmcpplus.Node
	for _, n := range list {
		n.Children = x.define(n.Children)
		if n.W != "component" {
			out = append(out, n)
			continue
		}
		name, _ := n.Props["name"].Str()
		decl, _ := n.Props["props"].Str()
		if _, core := vocabulary[name]; core || name == "" || slices.Contains([]string{"if", "else", "each", "insert", "component", "when", "variant", "use"}, name) {
			x.b.w.code(x.sc.pkg.id, "COMPONENT_NAME", name)
			continue
		}
		c := gpComponent{props: map[string]*string{}, body: n.Children}
		for _, p := range strings.Split(decl, ",") {
			if k, def, has := strings.Cut(strings.TrimSpace(p), "="); k != "" {
				if c.props[k] = nil; has {
					c.props[k] = &def
				}
			}
		}
		x.comps[name] = c
	}
	return out
}

// lookup builds what the names of a template read: the env's own, and "gmcp" with just the
// packages the paths ask for (a package name has dots, so the longest one that has data wins).
func (x *expander) lookup(t *ui.Template, e *env) func(string) (ui.Value, bool) {
	gmcp := map[string]any{}
	for _, p := range t.Paths() {
		if p[0] != "gmcp" {
			continue
		}
		for i := len(p); i > 1; i-- {
			if d := x.sc.data(strings.Join(p[1:i], ".")); d != nil {
				put(gmcp, p[1:i], d)
				break
			}
		}
	}
	return func(name string) (ui.Value, bool) {
		if v, ok := e.vars[name]; ok {
			return v, true
		}
		if name == "gmcp" {
			return gmcp, true
		}
		return nil, false
	}
}

// put sets d at path in a tree of maps, copying what it has to add to.
func put(m map[string]any, path []string, d any) {
	if len(path) == 1 {
		if have, ok := m[path[0]].(map[string]any); ok {
			if add, ok := d.(map[string]any); ok {
				both := maps.Clone(add)
				maps.Copy(both, have)
				m[path[0]] = both
			}
			return
		}
		m[path[0]] = d
		return
	}
	next, _ := m[path[0]].(map[string]any)
	next = maps.Clone(next)
	if next == nil {
		next = map[string]any{}
	}
	m[path[0]] = next
	put(next, path[1:], d)
}

// text is a string with its holes filled; false when it has none that parse.
func (x *expander) text(s string, e *env) (any, bool) {
	if !strings.ContainsAny(s, "{}") {
		return s, false
	}
	t, err := ui.ParseHoles(s)
	if err != nil {
		x.b.w.code(x.sc.pkg.id, "HOLE_TEXT", s)
		return s, false
	}
	return t.Eval(x.lookup(t, e)), true
}

// value fills the holes of a compiled value. What comes from data is a literal: it is not read
// again, so it cannot become a binding, a function or a token.
func (x *expander) value(v gmcpplus.Value, e *env) gmcpplus.Value {
	switch v.Kind {
	case gmcpplus.Literal:
		if s, ok := v.Lit.(string); ok {
			if out, changed := x.text(s, e); changed {
				return gmcpplus.Lit(out)
			}
		}
	case gmcpplus.Template:
		parts := slices.Clone(v.Parts)
		for i := range parts {
			parts[i] = x.value(parts[i], e)
		}
		v.Parts = parts
	}
	return v
}

// args fills the holes of an action's arguments.
func (x *expander) args(a any, e *env, depth int) any {
	if depth > 32 || gmcpplus.IsValueForm(a) {
		return a
	}
	switch v := a.(type) {
	case string:
		out, _ := x.text(v, e)
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = x.args(v[i], e, depth+1)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k := range v {
			out[k] = x.args(v[k], e, depth+1)
		}
		return out
	}
	return a
}

// test is the value of an "if" test or an "each" list.
func (x *expander) test(v gmcpplus.Value, e *env) any {
	s, ok := v.Str()
	if !ok {
		return x.sc.eval(v) // {@Pkg:path}
	}
	t, err := ui.ParseTest(s)
	if err != nil {
		x.b.w.code(x.sc.pkg.id, "HOLE_TEXT", s)
		return nil
	}
	return t.Eval(x.lookup(t, e))
}

func (x *expander) list(list []gmcpplus.Node, e *env) []gmcpplus.Node {
	var out []gmcpplus.Node
	var last *bool // the test of the "if" just before
	for _, n := range list {
		if x.count > maxNodes { // reported once; the rest of the lists is not walked
			break
		}
		// the install-time check has no data: it reads every branch once
		switch n.W {
		case "if":
			ok := ui.Truthy(x.test(n.Props["test"], e))
			last = &ok
			if ok || x.b.static {
				out = append(out, x.list(n.Children, e)...)
			}
			continue
		case "else":
			switch {
			case last == nil:
				x.b.w.code(x.sc.pkg.id, "ELSE_WITHOUT_IF", n.ID)
			case !*last || x.b.static:
				out = append(out, x.list(n.Children, e)...)
			}
		default:
			out = append(out, x.node(n, e)...)
		}
		last = nil
	}
	return out
}

func (x *expander) node(n gmcpplus.Node, e *env) []gmcpplus.Node {
	if x.count++; x.count > maxNodes {
		x.b.w.report(x.sc.pkg.id, "feature", "layout components", "limit_exceeded")
		return nil
	}
	switch n.W {
	case "insert":
		name, _ := n.Props["name"].Str()
		if content := e.slots[name]; len(content) > 0 {
			return x.list(content, e.caller)
		}
		return x.list(n.Children, e)
	case "each":
		return []gmcpplus.Node{x.each(n, e)}
	}
	if c, ok := x.comps[n.W]; ok {
		return x.use(c, n, e)
	}
	if len(n.Props) > 0 && n.W != "when" && n.W != "variant" {
		props := maps.Clone(n.Props)
		for name, v := range props {
			if !slices.Contains(literalAttrs, name) {
				props[name] = x.value(v, e)
			}
		}
		n.Props = props
	}
	if len(n.On) > 0 {
		n.On = slices.Clone(n.On)
		for i := range n.On {
			n.On[i].Args = x.args(n.On[i].Args, e, 0)
			if to := n.On[i].To; to != nil {
				v := x.value(*to, e)
				n.On[i].To = &v
			}
		}
	}
	if n.ID != "" {
		n.ID += e.suffix
	}
	n.Children = x.list(n.Children, e)
	return []gmcpplus.Node{n}
}

func (x *expander) each(n gmcpplus.Node, e *env) gmcpplus.Node {
	attr := func(name, or string) string {
		if s, ok := n.Props[name].Str(); ok && s != "" {
			return s
		}
		return or
	}
	as, key, box := attr("as", "item"), attr("key", ""), "vbox"
	if attr("dir", "") == "row" {
		box = "hbox"
	}
	out := gmcpplus.Node{W: box, ID: n.ID, Anchor: n.Anchor, Props: map[string]gmcpplus.Value{}}
	if out.ID != "" {
		out.ID += e.suffix
	}
	for name, v := range n.Props {
		if !slices.Contains([]string{"in", "as", "key", "dir"}, name) {
			out.Props[name] = x.value(v, e)
		}
	}
	items := entries(x.test(n.Props["in"], e), key)
	if x.b.static && len(items) == 0 {
		items = []eachEntry{{index: "0"}}
	}
	seen := map[string]bool{}
	for i, it := range items {
		if x.count > maxNodes {
			break
		}
		if i >= maxEach {
			x.b.w.report(x.sc.pkg.id, "feature", "layout each", "limit_exceeded")
			break
		}
		if seen[it.key] {
			it.key += "~" + strconv.Itoa(i)
		}
		seen[it.key] = true
		inner := *e
		inner.vars = maps.Clone(e.vars)
		if inner.vars == nil {
			inner.vars = map[string]any{}
		}
		inner.vars[as], inner.vars["index"], inner.vars["key"] = it.value, float64(i), it.index
		inner.suffix = e.suffix + "." + it.key
		out.Children = append(out.Children, x.list(n.Children, &inner)...)
	}
	return out
}

type eachEntry struct {
	value      any
	key, index string // key makes ids; index is what "{key}" reads
}

// entries are a list's items, or an object's values in the order of its keys.
func entries(v any, keyField string) []eachEntry {
	var out []eachEntry
	add := func(value any, k string) {
		id := k
		if m, ok := value.(map[string]any); ok {
			field := keyField
			if field == "" {
				field = "id"
			}
			if f := m[field]; f != nil {
				id = Text(f)
			}
		}
		out = append(out, eachEntry{value, id, k})
	}
	switch x := v.(type) {
	case []any:
		for i, value := range x {
			add(value, strconv.Itoa(i))
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			add(x[k], k)
		}
	}
	return out
}

func (x *expander) use(c gpComponent, n gmcpplus.Node, e *env) []gmcpplus.Node {
	if e.depth >= maxInner {
		x.b.w.report(x.sc.pkg.id, "feature", "layout components", "limit_exceeded")
		return nil
	}
	inner := &env{vars: maps.Clone(e.vars), suffix: e.suffix, slots: map[string][]gmcpplus.Node{}, caller: e, depth: e.depth + 1}
	if inner.vars == nil {
		inner.vars = map[string]any{}
	}
	if n.ID != "" {
		inner.suffix += "." + n.ID
	}
	for name, def := range c.props {
		v, given := n.Props[name]
		switch {
		case given:
			// {@Pkg:path} and tokens are read here; a string's holes in the caller's scope
			inner.vars[name] = x.sc.eval(x.value(v, e))
		case def != nil:
			inner.vars[name] = x.sc.eval(x.value(gmcpplus.ParseValue(*def), &env{}))
		default:
			inner.vars[name] = nil
		}
	}
	for _, k := range n.Children {
		into, _ := k.Props["into"].Str()
		if into != "" {
			k.Props = maps.Clone(k.Props)
			delete(k.Props, "into")
		}
		inner.slots[into] = append(inner.slots[into], k)
	}
	out := x.list(c.body, inner)
	// what the use says besides the component's props places its root
	for i := range out {
		props := maps.Clone(out[i].Props)
		if props == nil {
			props = map[string]gmcpplus.Value{}
		}
		for name, v := range n.Props {
			if _, own := c.props[name]; !own && name != "into" {
				props[name] = x.value(v, e)
			}
		}
		out[i].Props = props
	}
	if len(out) == 1 && n.ID != "" {
		out[0].ID = n.ID + e.suffix
	}
	return out
}

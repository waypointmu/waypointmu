// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// The template compiler (docs/design/41-component-system.md): a source tree of plain objects, with
// holes, components, "if", "each" and slots, becomes one widget tree whose live parts are
// bindings. Nothing of the source runs: the result is data.

const maxComponentDepth = 16

// controlNames are the elements the compiler reads itself.
var controlNames = []string{"if", "else", "each", "slot", "fragment", "ui", "component"}

// widgetAliases are the XML layouts' names.
var widgetAliases = map[string]string{"vbox": "col", "hbox": "row", "bar": "gauge"}

type component struct {
	props map[string]Value // name -> default
	view  map[string]Value
}

type compiler struct {
	comps       map[string]component
	next, nodes int
	depth       int
	steps       int // source items read, component uses and controls among them
}

// maxCompileSteps bounds the work of a compile: components that only use components make no nodes,
// so maxTreeNodes alone does not stop a fan-out of them.
const maxCompileSteps = 4 * maxTreeNodes

func (c *compiler) step() error {
	if c.steps++; c.steps > maxCompileSteps {
		return fmt.Errorf("ui: the template has more than %d items once its components are expanded", maxCompileSteps)
	}
	return nil
}

// scopeEnv is what a place in the source can read.
type scopeEnv struct {
	with   map[string]exprNode // a component's props
	names  map[string]bool     // each entries and vars
	slots  map[string][]Value  // the caller's content, by slot name
	caller *scopeEnv
	prefix string // ids inside a component use
}

// Compile turns a source into a widget tree. The source is an object, {components, view} or a
// bare node, or XML text.
func Compile(source Value) (*Node, error) {
	if s, ok := source.(string); ok {
		x, err := xmlSource(s)
		if err != nil {
			return nil, err
		}
		source = x
	}
	v, err := normValue(source)
	if err != nil {
		return nil, err
	}
	doc, ok := v.(map[string]Value)
	if !ok {
		return nil, fmt.Errorf("ui: compile wants an object or XML text")
	}
	c := &compiler{comps: map[string]component{}}
	if view, ok := doc["view"]; ok {
		if defs, ok := doc["components"].(map[string]Value); ok {
			for name, d := range defs {
				m, _ := d.(map[string]Value)
				cv, _ := m["view"].(map[string]Value)
				if cv == nil {
					return nil, fmt.Errorf("ui: component %s has no view", name)
				}
				if _, taken := Lookup(name); taken || widgetAliases[name] != "" || slices.Contains(controlNames, name) {
					return nil, fmt.Errorf("ui: component %s: the name is an element's", name)
				}
				props, _ := m["props"].(map[string]Value)
				c.comps[name] = component{props: props, view: cv}
			}
		}
		if doc, ok = view.(map[string]Value); !ok {
			return nil, fmt.Errorf("ui: view is not a node")
		}
	}
	out, err := c.node(doc, &scopeEnv{})
	if err != nil {
		return nil, err
	}
	var root *Node
	if len(out) == 1 {
		root = out[0]
	} else {
		root = &Node{ID: "root", Widget: "col", Children: out}
	}
	if err := validateTree(root); err != nil {
		return nil, err
	}
	return root, nil
}

func (c *compiler) id() NodeID {
	c.next++
	return NodeID("n" + strconv.Itoa(c.next))
}

func objOf(m map[string]Value, key string) (map[string]Value, error) {
	switch x := m[key].(type) {
	case nil:
		return nil, nil
	case map[string]Value:
		return x, nil
	case []Value: // an empty Lua table reads as a list
		if len(x) == 0 {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("ui: %q must be an object", key)
}

func listOf(m map[string]Value, key string) []Value {
	l, _ := m[key].([]Value)
	return l
}

// kids compiles a list of source nodes, pairing "if" with the "else" after it.
func (c *compiler) kids(list []Value, e *scopeEnv) ([]*Node, error) {
	var out []*Node
	var test exprNode // of the "if" just before
	for _, item := range list {
		if err := c.step(); err != nil {
			return nil, err
		}
		var src map[string]Value
		switch x := item.(type) {
		case nil, bool: // "cond && node" that was not
			continue
		case string:
			src = map[string]Value{"widget": "text", "props": map[string]Value{"value": x}}
		case map[string]Value:
			src = x
		case []Value:
			more, err := c.kids(x, e)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
			continue
		default:
			return nil, fmt.Errorf("ui: a child is not a node: %v", x)
		}
		switch src["widget"] {
		case "if":
			props, err := objOf(src, "props")
			if err != nil {
				return nil, err
			}
			if test, err = c.expression(props["test"], e); err != nil {
				return nil, fmt.Errorf("ui: if: %w", err)
			}
			more, err := c.guarded(src, test, e)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
		case "else":
			if test == nil {
				return nil, fmt.Errorf("ui: else has no if before it")
			}
			more, err := c.guarded(src, fold1(unaryNode{"!", test}), e)
			if err != nil {
				return nil, err
			}
			out, test = append(out, more...), nil
		default:
			test = nil
			more, err := c.node(src, e)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
		}
	}
	return out, nil
}

// expression is an "if" test or an "each" list: a hole, a bare expression or a value.
func (c *compiler) expression(v Value, e *scopeEnv) (exprNode, error) {
	s, ok := v.(string)
	if !ok {
		if v == nil {
			return nil, fmt.Errorf("an expression is missing")
		}
		return litNode{v}, nil
	}
	var x exprNode
	if strings.HasPrefix(strings.TrimSpace(s), "{") {
		ps, err := parseHoles(strings.TrimSpace(s))
		if err != nil {
			return nil, err
		}
		x = joinParts(ps)
	} else {
		var err error
		if x, err = parseHole(s); err != nil {
			return nil, err
		}
	}
	x = substExpr(x, e.with)
	return x, c.known(x, e, nil)
}

// known reports a name that is nothing a hole can read.
func (c *compiler) known(x exprNode, e *scopeEnv, props map[string]exprNode) (err error) {
	exprNames(x, func(n string) {
		if _, ok := props[n]; !ok && n != "gmcp" && n != "var" && n != "data" && !e.names[n] && err == nil {
			err = fmt.Errorf("unknown name %q (holes read gmcp, var, data, a component's props or an each entry)", n)
		}
	})
	return err
}

func (c *compiler) guarded(src map[string]Value, test exprNode, e *scopeEnv) ([]*Node, error) {
	if l, ok := test.(litNode); ok && !truthy(l.v) {
		return nil, nil
	}
	out, err := c.kids(listOf(src, "children"), e)
	if err != nil {
		return nil, err
	}
	if _, ok := test.(litNode); !ok {
		for _, n := range out {
			guard(n, test)
		}
	}
	return out, nil
}

// guard hides n while test is false (and while what already guards it is).
func guard(n *Node, test exprNode) {
	x := exprNode(unaryNode{"!", unaryNode{"!", test}})
	if src, ok := strings.CutPrefix(n.Bind["show_if"], "="); ok {
		if old, err := ParseExpr(src); err == nil {
			x = binNode{"&&", old.root, x}
		}
	}
	if v, ok := n.Props["show_if"].(bool); ok && !v && n.Bind["show_if"] == "" {
		return
	}
	setExpr(n, "show_if", x)
}

// node compiles one source node into none, one or several nodes.
func (c *compiler) node(src map[string]Value, e *scopeEnv) ([]*Node, error) {
	if err := c.step(); err != nil {
		return nil, err
	}
	name, _ := src["widget"].(string)
	if a := widgetAliases[name]; a != "" {
		name = a
	}
	switch name {
	case "":
		return nil, fmt.Errorf("ui: a node has no widget")
	case "if", "else":
		return c.kids([]Value{src}, e)
	case "fragment":
		return c.kids(listOf(src, "children"), e)
	case "slot":
		props, err := objOf(src, "props")
		if err != nil {
			return nil, err
		}
		slot, _ := props["name"].(string)
		if content, ok := e.slots[slot]; ok && len(content) > 0 {
			return c.kids(content, e.caller)
		}
		return c.kids(listOf(src, "children"), e)
	}
	if comp, ok := c.comps[name]; ok {
		return c.use(name, comp, src, e)
	}
	if c.nodes++; c.nodes > maxTreeNodes {
		return nil, fmt.Errorf("ui: the template has more than %d nodes", maxTreeNodes)
	}
	var n *Node
	var err error
	if name == "each" {
		n, err = c.each(src, e)
	} else {
		n, err = c.widget(name, src, e)
	}
	if err != nil {
		return nil, fmt.Errorf("ui: %s: %w", name, err)
	}
	return []*Node{n}, nil
}

func (c *compiler) nodeID(src map[string]Value, e *scopeEnv) NodeID {
	if id, _ := src["id"].(string); id != "" {
		return NodeID(e.prefix + id)
	}
	return c.id()
}

func (c *compiler) widget(name string, src map[string]Value, e *scopeEnv) (*Node, error) {
	spec, ok := Lookup(name)
	if !ok {
		return nil, fmt.Errorf("unknown widget or component %q", name)
	}
	n := &Node{ID: c.nodeID(src, e), Widget: name}
	props, err := objOf(src, "props")
	if err != nil {
		return nil, err
	}
	layout, err := objOf(src, "layout")
	if err != nil {
		return nil, err
	}
	if err := c.layout(&n.Layout, layout, e); err != nil {
		return nil, err
	}
	// the solver reads layout.dir only: say what the widget's name means
	if n.Layout.Dir == "" && slices.Contains([]string{"row", "col", "grid", "stack"}, name) {
		n.Layout.Dir = name
	}
	// vars and scope give their names to this node and those below
	inner := *e
	for _, key := range []string{"vars", "scope"} {
		if m, _ := props[key].(map[string]Value); len(m) > 0 {
			inner.names = maps.Clone(inner.names)
			if inner.names == nil {
				inner.names = map[string]bool{}
			}
			for k := range m {
				inner.names[k] = true
			}
		}
	}
	live := map[string]exprNode{}
	for _, k := range slices.Sorted(maps.Keys(props)) {
		v := props[k]
		ps, isProp := spec.prop(k)
		if !isProp {
			if k == "vars" || k == "scope" || k == "variants" || k == "menu" {
				setProp(n, k, v)
				continue
			}
			if err := c.layoutKey(&n.Layout, k, v, e); err != nil {
				return nil, err
			}
			continue
		}
		s, isStr := v.(string)
		if k == "style" || k == "a11y" || !isStr {
			setProp(n, k, v)
			continue
		}
		parts, err := parseHoles(s)
		if err != nil {
			return nil, err
		}
		if len(parts) == 1 && parts[0].x == nil || len(parts) == 0 {
			text := ""
			if len(parts) == 1 {
				text = parts[0].lit
			}
			sv, err := staticValue(name, ps, text)
			if err != nil {
				return nil, fmt.Errorf("prop %q: %w", k, err)
			}
			setProp(n, k, sv)
			continue
		}
		live[k] = substExpr(joinParts(parts), inner.with)
	}
	// a hole may read the node's other props ("{value}/{max}"): put their sources in its place
	for _, k := range slices.Sorted(maps.Keys(live)) {
		own := map[string]exprNode{}
		exprNames(live[k], func(name string) {
			if name == k || name == "gmcp" || name == "var" || name == "data" || inner.names[name] {
				return
			}
			if x, ok := live[name]; ok {
				own[name] = x
			} else if v, ok := n.Props[name]; ok {
				own[name] = litNode{v}
			}
		})
		x := substExpr(live[k], own)
		if tooBig(x) {
			return nil, fmt.Errorf("prop %q: %w", k, errExprTooBig)
		}
		if err := c.known(x, &inner, nil); err != nil {
			return nil, fmt.Errorf("prop %q: %w", k, err)
		}
		setExpr(n, k, x)
	}
	binds, err := objOf(src, "bind")
	if err != nil {
		return nil, err
	}
	for k, v := range binds {
		s, _ := v.(string)
		if expr, ok := strings.CutPrefix(s, "="); ok {
			x, err := ParseExpr(expr)
			if err != nil {
				return nil, err
			}
			sx := substExpr(x.root, inner.with)
			if tooBig(sx) {
				return nil, fmt.Errorf("bind %q: %w", k, errExprTooBig)
			}
			setExpr(n, k, sx)
		} else if s != "" {
			bindProp(n, k, s)
		}
	}
	on, err := objOf(src, "on")
	if err != nil {
		return nil, err
	}
	for ev, a := range on {
		var act Action
		switch x := a.(type) {
		case string:
			act.Command = x
		case map[string]Value:
			act.Command, _ = x["command"].(string)
			act.Callback, _ = x["callback"].(string)
			act.Args, _ = x["args"].(map[string]Value)
		default:
			return nil, fmt.Errorf("on.%s is not a command or an action", ev)
		}
		if n.On == nil {
			n.On = map[string]Action{}
		}
		n.On[ev] = act
	}
	if len(n.On) > 0 && len(inner.with) > 0 {
		subbed := &Node{On: n.On}
		substNode(subbed, inner.with)
	}
	children := listOf(src, "children")
	if len(children) > 0 {
		if !spec.Container {
			return nil, fmt.Errorf("takes no children")
		}
		if n.Children, err = c.kids(children, &inner); err != nil {
			return nil, err
		}
	}
	return n, nil
}

func (c *compiler) each(src map[string]Value, e *scopeEnv) (*Node, error) {
	props, err := objOf(src, "props")
	if err != nil {
		return nil, err
	}
	props = maps.Clone(props)
	if props == nil {
		props = map[string]Value{}
	}
	in, err := c.expression(props["in"], e)
	if err != nil {
		return nil, fmt.Errorf("in: %w", err)
	}
	as, _ := props["as"].(string)
	if as == "" {
		as = "item"
	}
	key, _ := props["key"].(string)
	dir, _ := props["dir"].(string)
	if dir != "row" {
		dir = "col"
	}
	for _, k := range []string{"in", "as", "key", "dir"} {
		delete(props, k)
	}
	n, err := c.widget(dir, map[string]Value{"id": src["id"], "props": props, "layout": src["layout"], "on": src["on"]}, e)
	if err != nil {
		return nil, err
	}
	inner := *e
	inner.names = maps.Clone(e.names)
	if inner.names == nil {
		inner.names = map[string]bool{}
	}
	inner.with = maps.Clone(e.with)
	for _, k := range []string{as, "index", "key"} {
		inner.names[k] = true
		delete(inner.with, k)
	}
	body, err := c.kids(listOf(src, "children"), &inner)
	if err != nil {
		return nil, err
	}
	for _, b := range body {
		walk(b, nil, func(x, _ *Node) bool {
			err = validateNode(x)
			return err == nil
		})
		if err != nil {
			return nil, err
		}
	}
	n.Each = &Each{In: printExpr(in), As: as, Key: key, Body: body}
	return n, nil
}

// use expands one use of a component.
func (c *compiler) use(name string, comp component, src map[string]Value, e *scopeEnv) ([]*Node, error) {
	if c.depth >= maxComponentDepth {
		return nil, fmt.Errorf("ui: components are nested deeper than %d", maxComponentDepth)
	}
	props, err := objOf(src, "props")
	if err != nil {
		return nil, err
	}
	layout, err := objOf(src, "layout")
	if err != nil {
		return nil, err
	}
	id := c.nodeID(src, e)
	inner := &scopeEnv{with: map[string]exprNode{}, names: e.names, slots: map[string][]Value{}, caller: e, prefix: string(id) + "."}
	for k, def := range comp.props {
		v, given := props[k]
		if !given {
			v = def
		}
		x := exprNode(litNode{v})
		if s, ok := v.(string); ok {
			parts, err := parseHoles(s)
			if err != nil {
				return nil, fmt.Errorf("ui: %s: prop %q: %w", name, k, err)
			}
			x = joinParts(parts)
			if given { // a default is read where it is declared: no names of the caller
				x = substExpr(x, e.with)
			}
			if err := c.known(x, e, nil); err != nil {
				return nil, fmt.Errorf("ui: %s: prop %q: %w", name, k, err)
			}
		}
		if tooBig(x) {
			return nil, fmt.Errorf("ui: %s: prop %q: %w", name, k, errExprTooBig)
		}
		inner.with[k] = x
	}
	for _, child := range listOf(src, "children") {
		slot := ""
		if m, ok := child.(map[string]Value); ok {
			if p, _ := m["props"].(map[string]Value); p != nil {
				if s, ok := p["slot"].(string); ok {
					slot = s
					rest := maps.Clone(p)
					delete(rest, "slot")
					m = maps.Clone(m)
					m["props"] = rest
					child = m
				}
			}
		}
		inner.slots[slot] = append(inner.slots[slot], child)
	}
	c.depth++
	out, err := c.node(comp.view, inner)
	c.depth--
	if err != nil {
		return nil, fmt.Errorf("ui: in component %s: %w", name, err)
	}
	// what the use says besides the component's props places its root
	for _, n := range out {
		if err := c.layout(&n.Layout, layout, e); err != nil {
			return nil, fmt.Errorf("ui: %s: %w", name, err)
		}
		for _, k := range slices.Sorted(maps.Keys(props)) {
			if _, own := comp.props[k]; own || k == "slot" {
				continue
			}
			if err := c.layoutKey(&n.Layout, k, props[k], e); err != nil {
				return nil, fmt.Errorf("ui: %s: %w", name, err)
			}
		}
	}
	if len(out) == 1 {
		if given, _ := src["id"].(string); given != "" {
			out[0].ID = id
		}
	}
	return out, nil
}

// staticValue is a fixed string as its prop's kind.
func staticValue(widget string, ps PropSpec, s string) (Value, error) {
	number := func() (Value, error) {
		f, ok := finite(s)
		if !ok {
			return nil, fmt.Errorf("%q is not a number", s)
		}
		return f, nil
	}
	switch ps.Kind {
	case KindNumber:
		return number()
	case KindBool:
		if s != "true" && s != "false" {
			return nil, fmt.Errorf("%q is not true or false", s)
		}
		return s == "true", nil
	case KindAny:
		switch {
		case ps.Name == "show_if":
			return s != "false", nil
		case numericProp(widget, ps.Name):
			if v, err := number(); err == nil {
				return v, nil
			}
		}
	}
	return s, checkKind(ps, s)
}

func (c *compiler) layout(l *Layout, m map[string]Value, e *scopeEnv) error {
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if k == "gui" || k == "tui" {
			sub, err := objOf(m, k)
			if err != nil {
				return err
			}
			o := &Layout{}
			if err := c.layout(o, sub, e); err != nil {
				return err
			}
			if k == "gui" {
				l.GUI = o
			} else {
				l.TUI = o
			}
			continue
		}
		if err := c.layoutKey(l, k, m[k], e); err != nil {
			return err
		}
	}
	return nil
}

// layoutKey sets one layout key from a value; holes must be fixed by then.
func (c *compiler) layoutKey(l *Layout, key string, v Value, e *scopeEnv) error {
	if s, ok := v.(string); ok && strings.Contains(s, "{") {
		parts, err := parseHoles(s)
		if err != nil {
			return err
		}
		lit, ok := substExpr(joinParts(parts), e.with).(litNode)
		if !ok {
			return fmt.Errorf("layout %q cannot be live", key)
		}
		v = lit.v
	}
	if v == nil {
		return nil
	}
	text := Format(v)
	num := func() (float64, error) {
		f, ok := finite(text)
		if !ok {
			return 0, fmt.Errorf("layout %q: %q is not a number", key, text)
		}
		return f, nil
	}
	length := func(dst *string) error {
		if _, err := ParseLength(text); err != nil {
			return err
		}
		*dst = text
		return nil
	}
	word := func(dst *string, allowed ...string) error {
		if !slices.Contains(allowed, text) {
			return fmt.Errorf("layout %q: %q is not one of %v", key, text, allowed)
		}
		*dst = text
		return nil
	}
	on := truthy(v) && text != "false" && text != "0"
	aligns := []string{"stretch", "start", "center", "end", "baseline"}
	switch strings.ReplaceAll(key, "-", "_") {
	case "dir":
		return word(&l.Dir, "row", "col", "grid", "stack", "abs")
	case "anchor":
		l.Anchor = text
	case "x":
		return length(&l.X)
	case "y":
		return length(&l.Y)
	case "w", "width":
		return length(&l.W)
	case "h", "height":
		return length(&l.H)
	case "min_w":
		return length(&l.MinW)
	case "min_h":
		return length(&l.MinH)
	case "max_w":
		return length(&l.MaxW)
	case "max_h":
		return length(&l.MaxH)
	case "gap":
		return length(&l.Gap)
	case "pad":
		return length(&l.Pad)
	case "basis", "size":
		return length(&l.Basis)
	case "weight":
		f, err := num()
		l.Weight = f
		return err
	case "grow":
		f, err := num()
		l.Grow = f
		return err
	case "shrink":
		f, err := num()
		l.Shrink = &f
		return err
	case "cols":
		f, err := num()
		l.Cols = int(f)
		return err
	case "order":
		f, err := num()
		l.Order = int(f)
		return err
	case "overflow":
		return word(&l.Overflow, "clip", "wrap", "scroll")
	case "justify":
		return word(&l.Justify, "start", "center", "end", "space-between", "space-around", "space-evenly")
	case "align":
		return word(&l.Align, aligns...)
	case "align_self":
		return word(&l.AlignSelf, aligns...)
	case "wrap":
		l.Wrap = on
	case "collapse":
		l.Collapse = on
	case "hidden":
		l.Hidden = on
	case "only":
		if list, ok := v.([]Value); ok {
			for _, x := range list {
				l.Only = append(l.Only, Format(x))
			}
		} else {
			l.Only = strings.Fields(text)
		}
	default:
		return fmt.Errorf("unknown prop %q", key)
	}
	return nil
}

// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The runtime half of "each" (docs/design/41-component-system.md section 3): the engine makes a
// list's children from the data and sends only what changed.

const (
	maxEachItems = 500
	maxTreeNodes = 5000
	// the nodes one update may copy, the templates of inner lists (which each item copies) too
	maxEachCopies = 20 * maxTreeNodes
)

// eachBudget is what is left to the lists of one update.
type eachBudget struct{ nodes, copies int }

// templateSize counts a node, its children and the bodies of its lists.
func templateSize(n *Node) int {
	c := 1
	for _, k := range n.Children {
		c += templateSize(k)
	}
	if n.Each != nil {
		for _, k := range n.Each.Body {
			c += templateSize(k)
		}
	}
	return c
}

func countAll(n *Node) int {
	c := 0
	walk(n, nil, func(*Node, *Node) bool { c++; return true })
	return c
}

func stripEach(n *Node) {
	walk(n, nil, func(x, _ *Node) bool { x.Each = nil; return true })
}

func validateEach(n *Node) error {
	e := n.Each
	if e == nil {
		return nil
	}
	if w, _ := Lookup(n.Widget); !w.Container {
		return fmt.Errorf("ui: node %s: widget %q takes no each", n.ID, n.Widget)
	}
	if _, err := ParseExpr(e.In); err != nil {
		return fmt.Errorf("ui: node %s: each: %w", n.ID, err)
	}
	var err error
	for _, b := range e.Body {
		walk(b, nil, func(x, _ *Node) bool {
			if err = validateNode(x); err != nil {
				err = fmt.Errorf("ui: node %s: each: %w", n.ID, err)
				return false
			}
			for _, prop := range sortedBinds(x) {
				if err = checkBinding(x.Bind[prop]); err != nil {
					return false
				}
			}
			err = validateEach(x)
			return err == nil
		})
	}
	return err
}

// expandEach brings every list's children up to date with the data and returns the changes.
func (t *Trees) expandEach(ts *TreeSnapshot) []Patch {
	var out []Patch
	// the whole tree stays inside the limit
	budget := &eachBudget{maxTreeNodes - countAll(ts.Root), maxEachCopies}
	var visit func(n *Node, anc []*Node)
	visit = func(n *Node, anc []*Node) {
		// a list that lists what it did is kept (its bindings follow the data like any other);
		// the lists inside it are looked at one by one
		if n.Each != nil && !t.sameList(ts, n, anc) {
			budget.nodes += countAll(n) - 1
			next := t.makeEach(ts, n, anc, budget)
			out = append(out, diffEach(ts.ID, n, next)...)
			return
		}
		anc = append(anc, n)
		for _, c := range n.Children {
			visit(c, anc)
		}
	}
	visit(ts.Root, nil)
	return out
}

// list is what n's each lists now.
func (t *Trees) list(ts *TreeSnapshot, n *Node, anc []*Node) (Value, bool) {
	ex, err := t.expr(n.Each.In)
	if err != nil {
		return nil, false
	}
	return ex.Eval(t.scope(ts.Session, ts.Owner, n, anc)), true
}

func (t *Trees) sameList(ts *TreeSnapshot, n *Node, anc []*Node) bool {
	if n.listed == nil {
		return false
	}
	v, ok := t.list(ts, n, anc)
	if !ok || !reflect.DeepEqual(v, *n.listed) {
		return false
	}
	n.listed = &v // let the older data go
	return true
}

func listSize(v Value) int {
	switch x := v.(type) {
	case []Value:
		return len(x)
	case map[string]Value:
		return len(x)
	}
	return 0
}

// cutShort reports a list once: it is made again with every update.
func (t *Trees) cutShort(ts *TreeSnapshot, n *Node, msg string) {
	if n.warned || t.opt.Warn == nil {
		return
	}
	n.warned = true
	t.opt.Warn(ts.Session, ts.Owner, msg)
}

// entry is one item of an each's list.
type entry struct {
	key   string
	value Value
}

func eachEntries(e *Each, v Value) []entry {
	var out []entry
	switch x := v.(type) {
	case []Value:
		for i, item := range x {
			key := strconv.Itoa(i)
			if m, ok := item.(map[string]Value); ok {
				field := e.Key
				if field == "" {
					field = "id"
				}
				if k := Format(m[field]); k != "" {
					key = k
				}
			}
			out = append(out, entry{key, item})
		}
	case map[string]Value:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, entry{k, x[k]})
		}
	}
	return out[:min(len(out), maxEachItems)]
}

// makeEach is the children n's list should have now, bound and with their own lists made.
func (t *Trees) makeEach(ts *TreeSnapshot, n *Node, anc []*Node, budget *eachBudget) []*Node {
	n.listed = nil
	list, ok := t.list(ts, n, anc)
	if !ok {
		return nil
	}
	as := n.Each.As
	if as == "" {
		as = "item"
	}
	var out []*Node
	seen := map[string]bool{}
	chain := append(slices.Clone(anc), n)
	entries := eachEntries(n.Each, list)
	if size := listSize(list); size > len(entries) {
		t.cutShort(ts, n, fmt.Sprintf("list %s shows %d of its %d entries", n.ID, len(entries), size))
	}
	for i, en := range entries {
		key := strings.Map(func(r rune) rune {
			if r < ' ' || r == '.' {
				return '_'
			}
			return r
		}, en.key)
		for base, c := key, 1; seen[key]; c++ { // an entry's own key may look like a numbered one
			key = base + "~" + strconv.Itoa(c)
		}
		seen[key] = true
		vals := map[string]Value{as: en.value, "index": float64(i), "key": en.key}
		k := 0
		for _, b := range n.Each.Body {
			if budget.copies -= templateSize(b); budget.copies < 0 {
				t.cutShort(ts, n, fmt.Sprintf("list %s shows %d of its %d entries: the tree is full", n.ID, i, len(entries)))
				return out
			}
			c := b.Clone()
			walk(c, nil, func(x, _ *Node) bool {
				x.ID = NodeID(string(n.ID) + "." + key + "." + strconv.Itoa(k))
				k++
				substNode(x, literals(vals))
				return true
			})
			if budget.nodes -= countAll(c); budget.nodes < 0 {
				t.cutShort(ts, n, fmt.Sprintf("list %s shows %d of its %d entries: the tree is full", n.ID, i, len(entries)))
				return out
			}
			t.fill(ts, c, chain, budget)
			out = append(out, c)
		}
	}
	n.listed = &list // only here: a list cut short by a budget is tried again
	return out
}

// fill binds a newly made subtree with the current data.
func (t *Trees) fill(ts *TreeSnapshot, n *Node, anc []*Node, budget *eachBudget) {
	for _, computed := range []bool{false, true} {
		for _, prop := range sortedBinds(n) {
			src := n.Bind[prop]
			if strings.HasPrefix(src, "=") != computed {
				continue
			}
			var v Value
			if computed {
				e, err := t.expr(src[1:])
				if err != nil {
					continue
				}
				v = e.Eval(t.scope(ts.Session, ts.Owner, n, anc))
			} else {
				p, err := ParsePath(src)
				if err != nil {
					continue
				}
				v = t.evalPath(ts.Session, p)
			}
			setProp(n, prop, fitProp(n.Widget, prop, v))
		}
	}
	if n.Each != nil {
		n.Children = t.makeEach(ts, n, anc, budget)
		return
	}
	chain := append(slices.Clone(anc), n)
	for _, c := range n.Children {
		t.fill(ts, c, chain, budget)
	}
}

func setProp(n *Node, prop string, v Value) {
	if v == nil {
		delete(n.Props, prop)
		return
	}
	if n.Props == nil {
		n.Props = map[string]Value{}
	}
	n.Props[prop] = cloneValue(v)
}

// fitProp converts a bound value to its prop's kind (GMCP sends numbers as text); what cannot be
// converted is nil, which leaves the prop unset.
func fitProp(widget, prop string, v Value) Value {
	if v == nil {
		return nil
	}
	if f, ok := v.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
		return nil // no head can be sent it
	}
	w, ok := Lookup(widget)
	if !ok {
		return v
	}
	ps, ok := w.prop(prop)
	if !ok {
		return v
	}
	switch ps.Kind {
	case KindNumber:
		if f, ok := finite(v); ok {
			return f
		}
		return nil
	case KindBool:
		if x, ok := v.(string); ok && (x == "false" || x == "0") {
			return false
		}
		return truthy(v)
	case KindString:
		if _, ok := v.(string); !ok {
			v = Format(v)
		}
		if len(ps.Enum) > 0 && !slices.Contains(ps.Enum, v.(string)) {
			return nil
		}
		return v
	}
	if numericProp(widget, prop) {
		if f, ok := finite(v); ok {
			return f
		}
	}
	if checkKind(ps, v) != nil {
		return nil
	}
	return v
}

// numericProp is a prop of any kind that is a number where it can be one (a gauge's value).
func numericProp(widget, prop string) bool {
	return (prop == "value" || prop == "max") && slices.Contains([]string{"gauge", "meter", "slider", "spark", "graph"}, widget)
}

func ids(ns []*Node, keep map[NodeID]bool) []NodeID {
	var out []NodeID
	for _, n := range ns {
		if keep == nil || keep[n.ID] {
			out = append(out, n.ID)
		}
	}
	return out
}

// diffEach turns n's children into next and returns the patches that do the same to a follower.
func diffEach(tree string, n *Node, next []*Node) []Patch {
	old := map[NodeID]*Node{}
	for _, c := range n.Children {
		old[c.ID] = c
	}
	now := map[NodeID]bool{}
	for _, c := range next {
		now[c.ID] = true
	}
	was := map[NodeID]bool{}
	for id := range old {
		was[id] = true
	}
	if !slices.Equal(ids(n.Children, now), ids(next, was)) { // the order changed
		n.Children = next
		return []Patch{{Op: OpReplace, Tree: tree, Node: n.ID, Sub: n.Clone()}}
	}
	var out []Patch
	for _, c := range n.Children {
		if !now[c.ID] {
			out = append(out, Patch{Op: OpRemove, Tree: tree, Node: c.ID})
		}
	}
	for i, c := range next {
		if o := old[c.ID]; o != nil {
			out = append(out, diffNode(tree, o, c)...)
		} else {
			out = append(out, Patch{Op: OpInsert, Tree: tree, Node: n.ID, Index: i, Sub: c.Clone()})
		}
	}
	n.Children = next
	return out
}

// diffNode is the patches from o to c, two nodes with the same id.
func diffNode(tree string, o, c *Node) []Patch {
	if o.Widget != c.Widget || !reflect.DeepEqual(o.On, c.On) || !slices.Equal(ids(o.Children, nil), ids(c.Children, nil)) {
		return []Patch{{Op: OpReplace, Tree: tree, Node: o.ID, Sub: c.Clone()}}
	}
	var out []Patch
	props := map[string]bool{}
	for k := range o.Props {
		props[k] = true
	}
	for k := range c.Props {
		props[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if !reflect.DeepEqual(o.Props[k], c.Props[k]) {
			out = append(out, Patch{Op: OpSetProp, Tree: tree, Node: o.ID, Prop: k, Value: cloneValue(c.Props[k])})
		}
	}
	binds := map[string]bool{}
	for k := range o.Bind {
		binds[k] = true
	}
	for k := range c.Bind {
		binds[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(binds)) {
		if o.Bind[k] != c.Bind[k] {
			out = append(out, Patch{Op: OpBind, Tree: tree, Node: o.ID, Prop: k, Value: c.Bind[k]})
		}
	}
	if !reflect.DeepEqual(o.Layout, c.Layout) {
		l := cloneLayout(c.Layout)
		out = append(out, Patch{Op: OpSetLayout, Tree: tree, Node: o.ID, Layout: &l})
	}
	for i := range c.Children {
		out = append(out, diffNode(tree, o.Children[i], c.Children[i])...)
	}
	return out
}

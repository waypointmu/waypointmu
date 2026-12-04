// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"path"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// The query and batch API (16 2.14): every call crosses a language boundary, so queries return
// whole result sets and bulk changes are one batch (one patch, one relayout, one change event per
// element).

// Query selects elements. Every field set must match. Name may hold * and ? wildcards.
type Query struct {
	Name     string   `json:"name,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Owner    ui.Owner `json:"owner,omitempty"`
	Parent   string   `json:"parent,omitempty"` // direct children of this element
	Within   string   `json:"within,omitempty"` // anywhere inside this element
	Selector string   `json:"selector,omitempty"`
}

// Find returns the names of the elements owner may see that match q, in document order (each
// root, then its children depth first).
func (e *Elements) Find(owner ui.Owner, q Query) ([]string, error) {
	var sel []selStep
	if q.Selector != "" {
		var err error
		if sel, err = parseSelector(q.Selector); err != nil {
			return nil, err
		}
	}
	if q.Kind != "" {
		if k, ok := KindOfElement(q.Kind); ok {
			q.Kind = k.Name
		}
	}
	var out []string
	var walk func(names []string)
	walk = func(names []string) {
		for _, n := range names {
			el := e.els[n]
			if el == nil {
				continue
			}
			if e.w.mayTouch(owner, el.Owner) && e.matchQuery(el, q, sel) {
				out = append(out, n)
			}
			walk(el.Kids)
		}
	}
	walk(e.roots)
	return out, nil
}

func (e *Elements) matchQuery(el *Element, q Query, sel []selStep) bool {
	if q.Name != "" {
		if ok, _ := path.Match(q.Name, el.Name); !ok {
			return false
		}
	}
	if q.Kind != "" && el.Kind != q.Kind {
		return false
	}
	if q.Owner != "" && el.Owner != q.Owner {
		return false
	}
	if q.Parent != "" && el.Parent != q.Parent {
		return false
	}
	if q.Within != "" {
		in := false
		for p := el.Parent; p != ""; p = e.els[p].Parent {
			if p == q.Within {
				in = true
				break
			}
		}
		if !in {
			return false
		}
	}
	return sel == nil || e.matchSel(el, sel, len(sel)-1)
}

// A selector, CSS-like: kind (or *), #name, .class (the class prop), [prop=value] or
// [prop!=value] (props, and the pseudo-props name, kind, owner), joined by " " (inside) and ">"
// (directly inside). "hbox > label.hp", "adjustable gauge[orientation=vertical]".
type selStep struct {
	comb    byte // ' ' or '>' to the step before (0 for the first)
	kind    string
	name    string
	classes []string
	attrs   [][3]string // prop, op, value
}

func parseSelector(s string) ([]selStep, error) {
	var out []selStep
	s = strings.TrimSpace(s)
	comb := byte(0)
	for s != "" {
		st := selStep{comb: comb}
		i := 0
		for i < len(s) && !strings.ContainsRune(" >#.[", rune(s[i])) {
			i++
		}
		if k := s[:i]; k != "" && k != "*" {
			kk, ok := KindOfElement(k)
			if !ok {
				return nil, fmt.Errorf("wm: selector: unknown kind %q", k)
			}
			st.kind = kk.Name
		}
		s = s[i:]
		for s != "" && strings.ContainsRune("#.[", rune(s[0])) {
			switch s[0] {
			case '#', '.':
				j := 1
				for j < len(s) && !strings.ContainsRune(" >#.[", rune(s[j])) {
					j++
				}
				if j == 1 {
					return nil, fmt.Errorf("wm: selector: %q needs a name after it", s[:1])
				}
				if s[0] == '#' {
					st.name = s[1:j]
				} else {
					st.classes = append(st.classes, s[1:j])
				}
				s = s[j:]
			case '[':
				j := strings.IndexByte(s, ']')
				if j < 0 {
					return nil, fmt.Errorf("wm: selector: unclosed [")
				}
				body := s[1:j]
				op := "="
				k, v, ok := strings.Cut(body, "!=")
				if ok {
					op = "!="
				} else if k, v, ok = strings.Cut(body, "="); !ok {
					k, v, op = body, "", "has"
				}
				st.attrs = append(st.attrs, [3]string{strings.TrimSpace(k), op, strings.Trim(strings.TrimSpace(v), `"'`)})
				s = s[j+1:]
			}
		}
		out = append(out, st)
		t := strings.TrimLeft(s, " ")
		switch {
		case t == "":
			s = ""
		case t[0] == '>':
			comb, s = '>', strings.TrimLeft(t[1:], " ")
		case len(t) < len(s):
			comb, s = ' ', t
		default:
			return nil, fmt.Errorf("wm: selector: unexpected %q", t)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("wm: empty selector")
	}
	return out, nil
}

func (e *Elements) matchStep(el *Element, st selStep) bool {
	if st.kind != "" && el.Kind != st.kind {
		return false
	}
	if st.name != "" && el.Name != st.name {
		return false
	}
	if len(st.classes) > 0 {
		cls := strings.Fields(fmt.Sprint(e.value(el, "class")))
		for _, c := range st.classes {
			found := false
			for _, have := range cls {
				if have == c {
					found = true
				}
			}
			if !found {
				return false
			}
		}
	}
	for _, a := range st.attrs {
		var v ui.Value
		switch a[0] {
		case "name":
			v = el.Name
		case "kind":
			v = el.Kind
		case "owner":
			v = string(el.Owner)
		default:
			if _, ok := el.spec.Prop(a[0]); ok {
				v = e.value(el, a[0])
			} else if f, ok := el.fields[a[0]]; ok {
				v = f.Value
			}
		}
		switch a[1] {
		case "has":
			if v == nil {
				return false
			}
		case "=":
			if v == nil || ui.Format(v) != a[2] {
				return false
			}
		case "!=":
			if v != nil && ui.Format(v) == a[2] {
				return false
			}
		}
	}
	return true
}

func (e *Elements) matchSel(el *Element, sel []selStep, i int) bool {
	if !e.matchStep(el, sel[i]) {
		return false
	}
	if i == 0 {
		return true
	}
	switch sel[i].comb {
	case '>':
		p := e.els[el.Parent]
		return p != nil && e.matchSel(p, sel, i-1)
	default:
		for p := e.els[el.Parent]; p != nil; p = e.els[p.Parent] {
			if e.matchSel(p, sel, i-1) {
				return true
			}
		}
		return false
	}
}

// TreeNode is one element in a Tree: its effective props, shared fields, where it is on the head
// asked for, and its children.
type TreeNode struct {
	Name     string              `json:"name"`
	Kind     string              `json:"kind"`
	Owner    ui.Owner            `json:"owner"`
	Props    map[string]ui.Value `json:"props"`
	Fields   map[string]ui.Value `json:"fields,omitempty"`
	Layout   Geometry            `json:"layout"`
	Children []TreeNode          `json:"children,omitempty"`
}

// Tree returns an element's subtree with computed layout, styles and owners ("" every root owner
// may see), solved on a head ("" the GUI head, else the first).
func (e *Elements) Tree(owner ui.Owner, name, head string) ([]TreeNode, error) {
	if e.dirty {
		e.render()
	}
	h, err := e.w.pickHead(head)
	if err != nil {
		return nil, err
	}
	var names []string
	if name == "" {
		for _, n := range e.roots {
			if e.w.mayTouch(owner, e.els[n].Owner) {
				names = append(names, n)
			}
		}
	} else {
		if _, err := e.el(owner, name); err != nil {
			return nil, err
		}
		names = []string{name}
	}
	var build func(n string) TreeNode
	build = func(n string) TreeNode {
		el := e.els[n]
		t := TreeNode{Name: n, Kind: el.Kind, Owner: el.Owner, Props: e.allProps(el), Layout: e.geometry(el, h)}
		if len(el.fields) > 0 {
			t.Fields = map[string]ui.Value{}
			for k, f := range el.fields {
				t.Fields[k] = cloneValue(f.Value)
			}
		}
		for _, k := range el.Kids {
			if e.els[k] != nil {
				t.Children = append(t.Children, build(k))
			}
		}
		return t
	}
	out := make([]TreeNode, 0, len(names))
	for _, n := range names {
		out = append(out, build(n))
	}
	return out, nil
}

// Change is one element's props in an Update.
type Change struct {
	Name  string              `json:"name"`
	Props map[string]ui.Value `json:"props"`
}

// Update applies many elements' changes as one batch: one patch per window, one change event
// per element. It stops at the first refusal (what came before it stays applied).
func (e *Elements) Update(owner ui.Owner, changes []Change) error {
	return e.Batch(func() error {
		for _, c := range changes {
			if err := e.Set(owner, c.Name, c.Props); err != nil {
				return fmt.Errorf("%s: %w", c.Name, err)
			}
		}
		return nil
	})
}

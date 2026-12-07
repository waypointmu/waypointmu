// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "maps"

import "encoding/json"

// NodeID names a node. IDs are unique within a tree and stable for the tree's life:
// patches, bindings and events all address nodes by ID.
type NodeID string

// Value is a JSON-shaped value: nil, string, float64, bool, []any or map[string]any.
// Other numeric types are accepted on input and normalised to float64.
type Value = any

// Owner is who mounted a tree or owns a data root: "user", "pkg:<id>", "ext:<id>", "engine".
// It becomes perm.Principal once the perm package defines it.
type Owner string

// Node is one widget in a tree (docs/design/03-go-client-api.md, "ui").
type Node struct {
	ID       NodeID            `json:"id"`
	Widget   string            `json:"widget"`
	Props    map[string]Value  `json:"props,omitempty"`
	Bind     map[string]string `json:"bind,omitempty"` // prop -> data path ("@gmcp.Char.Vitals.hp")
	On       map[string]Action `json:"on,omitempty"`   // event -> action
	Layout   Layout            `json:"layout,omitzero"`
	Children []*Node           `json:"children,omitempty"`
}

// Layout is a node's placement (docs/design/04-widget-display-standard.md section 2).
type Layout struct {
	Dir      string   `json:"dir,omitempty"`    // "row" | "col" | "grid" | "stack" | "abs"
	Anchor   string   `json:"anchor,omitempty"` // a child of a canvas takes the box of this named part
	X        string   `json:"x,omitempty"`      // with the parent's dir "abs": "50%", "20px", "12c", "100%-2c", "-10c"
	Y        string   `json:"y,omitempty"`
	W        string   `json:"w,omitempty"` // size along both axes for abs children, along the main axis otherwise
	H        string   `json:"h,omitempty"`
	MinW     string   `json:"min_w,omitempty"`
	MinH     string   `json:"min_h,omitempty"`
	MaxW     string   `json:"max_w,omitempty"`
	MaxH     string   `json:"max_h,omitempty"`
	Gap      string   `json:"gap,omitempty"`
	Pad      string   `json:"pad,omitempty"`
	Weight   float64  `json:"weight,omitempty"` // CMCP weight: same as "<weight>fr"
	Cols     int      `json:"cols,omitempty"`   // dir "grid": column count (default 2)
	Overflow string   `json:"overflow,omitempty"`
	Collapse bool     `json:"collapse,omitempty"` // hides first when space is short
	Hidden   bool     `json:"hidden,omitempty"`
	Order    int      `json:"order,omitempty"`
	Only     []string `json:"only,omitempty"` // front ends that show this node ("gui", "tui"); empty = all
	GUI      *Layout  `json:"gui,omitempty"`  // per-front-end overrides (layout.gui / layout.tui)
	TUI      *Layout  `json:"tui,omitempty"`
}

// Action is what an event does: a command run as if typed (CMCP's rule) or a script
// callback by id, routed to the tree's owner.
type Action struct {
	Command  string           `json:"command,omitempty"`
	Callback string           `json:"callback,omitempty"`
	Args     map[string]Value `json:"args,omitempty"`
}

// Surface is where a tree is presented (CMCP 11.1 plus overlay and workspace).
type Surface struct {
	Kind  string `json:"kind"`           // "screen" | "panel" | "dock" | "float" | "window" | "overlay" | "workspace"
	Dock  string `json:"dock,omitempty"` // "left" | "right" | "top" | "bottom"
	Title string `json:"title,omitempty"`
}

// Clone returns a deep copy of n.
func (n *Node) Clone() *Node {
	if n == nil {
		return nil
	}
	c := &Node{ID: n.ID, Widget: n.Widget, Layout: cloneLayout(n.Layout)}
	if n.Props != nil {
		c.Props = make(map[string]Value, len(n.Props))
		for k, v := range n.Props {
			c.Props[k] = cloneValue(v)
		}
	}
	if n.Bind != nil {
		c.Bind = make(map[string]string, len(n.Bind))
		maps.Copy(c.Bind, n.Bind)
	}
	if n.On != nil {
		c.On = make(map[string]Action, len(n.On))
		for k, a := range n.On {
			a2 := a
			if a.Args != nil {
				a2.Args = cloneValue(a.Args).(map[string]Value)
			}
			c.On[k] = a2
		}
	}
	for _, ch := range n.Children {
		c.Children = append(c.Children, ch.Clone())
	}
	return c
}

func cloneLayout(l Layout) Layout {
	c := l
	if l.Only != nil {
		c.Only = append([]string(nil), l.Only...)
	}
	if l.GUI != nil {
		g := cloneLayout(*l.GUI)
		c.GUI = &g
	}
	if l.TUI != nil {
		t := cloneLayout(*l.TUI)
		c.TUI = &t
	}
	return c
}

// Norm converts v to its JSON shape (numbers to float64, typed slices and maps to []any and
// map[string]any), as props and data are kept.
func Norm(v Value) (Value, error) { return normValue(v) }

// normValue converts v to its JSON shape (numbers to float64, typed slices and maps to
// []any and map[string]any) so values compare and serialise the same everywhere.
func normValue(v Value) (Value, error) {
	switch x := v.(type) {
	case nil, string, bool, float64:
		return x, nil
	case map[string]Value:
		m := make(map[string]Value, len(x))
		for k, e := range x {
			ne, err := normValue(e)
			if err != nil {
				return nil, err
			}
			m[k] = ne
		}
		return m, nil
	case []Value:
		s := make([]Value, len(x))
		for i, e := range x {
			ne, err := normValue(e)
			if err != nil {
				return nil, err
			}
			s[i] = ne
		}
		return s, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out Value
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func cloneValue(v Value) Value {
	switch x := v.(type) {
	case map[string]Value:
		m := make(map[string]Value, len(x))
		for k, e := range x {
			m[k] = cloneValue(e)
		}
		return m
	case []Value:
		s := make([]Value, len(x))
		for i, e := range x {
			s[i] = cloneValue(e)
		}
		return s
	}
	return v
}

// walk calls fn for n and every descendant, depth first, with each node's parent.
func walk(n, parent *Node, fn func(n, parent *Node) bool) bool {
	if n == nil {
		return true
	}
	if !fn(n, parent) {
		return false
	}
	for _, c := range n.Children {
		if !walk(c, n, fn) {
			return false
		}
	}
	return true
}

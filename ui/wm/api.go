// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/ui"
)

// The window model's script API, as one table (16 2.14, 4.1: "generated into every binding from
// one table"): Lua's wpmu.ui.el and JS's wpmu.ui.el are made by looping over APIOps, so the two
// cannot drift. Arguments and results are JSON-shaped (the bindings convert); a function argument
// reaches Go as Call.Fn. Names are camelCase; Lua gets them in snake_case (LuaName).

// Call is one call of an op from a language.
type Call struct {
	E     *Elements
	Owner ui.Owner
	By    string // groups subscriptions for cleanup (the script, the realm)
	Lang  string // lua | js | tf
	Args  []any
	// Fn runs the language function passed at Args[FnArg] (on: per event, with the event;
	// batch: once, with no arguments). Nil when the op takes none.
	Fn func(args ...any) error
}

// APIOp is one function.
type APIOp struct {
	Name   string
	Params []string
	FnArg  int  // the index of a function argument, -1 for none
	Reads  bool // only reads (allowed while a script replays backlog)
	Doc    string
	Do     func(c *Call) (any, error)
}

func (c *Call) str(i int) string {
	if i < len(c.Args) {
		s, _ := c.Args[i].(string)
		return s
	}
	return ""
}

func (c *Call) num(i int, def float64) float64 {
	if i < len(c.Args) {
		if f, ok := c.Args[i].(float64); ok {
			return f
		}
	}
	return def
}

func (c *Call) obj(i int) map[string]ui.Value {
	if i < len(c.Args) {
		m, _ := c.Args[i].(map[string]any)
		return m
	}
	return nil
}

func (c *Call) strs(i int) []string {
	if i >= len(c.Args) {
		return nil
	}
	l, _ := c.Args[i].([]any)
	var out []string
	for _, v := range l {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// path reads a field path: a string ("meta.colours.2", numbers 0-based) or a list of keys.
func (c *Call) path(i int) []any {
	if i >= len(c.Args) || c.Args[i] == nil {
		return nil
	}
	var steps []any
	switch p := c.Args[i].(type) {
	case string:
		if p == "" {
			return nil
		}
		for _, s := range strings.Split(p, ".") {
			steps = append(steps, s)
		}
	case []any:
		steps = p
	}
	for j, s := range steps {
		switch x := s.(type) {
		case float64:
			steps[j] = int(x)
		case string:
			if k, err := strconv.Atoi(x); err == nil && k >= 0 {
				steps[j] = k
			}
		}
	}
	return steps
}

// APIOps is wpmu.ui.el's functions.
var APIOps = []APIOp{
	{Name: "kinds", Reads: true, FnArg: -1, Doc: "the element kinds with their props and events", Do: func(c *Call) (any, error) { return Kinds(), nil }},
	{Name: "create", Params: []string{"kind", "name", "props"}, FnArg: -1, Doc: "make an element (props.parent puts it in a container); returns its name",
		Do: func(c *Call) (any, error) {
			props := c.obj(2)
			parent, _ := props["parent"].(string)
			if name, ok := RefName(props["parent"]); ok {
				parent = name
			}
			p := map[string]ui.Value{}
			for k, v := range props {
				if k != "parent" {
					p[k] = v
				}
			}
			var fields map[string]ui.Value
			if k, ok := KindOfElement(c.str(0)); ok {
				for n, v := range p {
					if _, isProp := k.Prop(n); !isProp {
						if fields == nil {
							fields = map[string]ui.Value{}
						}
						fields[n] = v
						delete(p, n)
					}
				}
			}
			el, err := c.E.Create(c.Owner, c.str(0), c.str(1), parent, p)
			if err != nil {
				return nil, err
			}
			for _, n := range sortedKeys(fields) {
				if err := c.E.SetField(c.Owner, el.Name, n, nil, fields[n], c.Lang); err != nil {
					return nil, err
				}
			}
			return el.Name, nil
		}},
	{Name: "set", Params: []string{"name", "props"}, FnArg: -1, Doc: "change props (names that are no prop are shared fields)",
		Do: func(c *Call) (any, error) { return true, c.E.Set(c.Owner, c.str(0), c.obj(1)) }},
	{Name: "bind", Params: []string{"name", "prop", "source"}, FnArg: -1, Doc: "bind a prop to a data source (gmcp:, data:, var: or =expr); the prop follows it and a change raises change",
		Do: func(c *Call) (any, error) { return true, c.E.Bind(c.Owner, c.str(0), c.str(1), c.str(2)) }},
	{Name: "setState", Params: []string{"name", "state", "on"}, FnArg: -1, Doc: "mark an element state (hover, down, focus, selected) as holding or not; its states overrides apply while it holds",
		Do: func(c *Call) (any, error) {
			on, _ := argAt(c.Args, 2).(bool)
			return true, c.E.SetState(c.Owner, c.str(0), c.str(1), on)
		}},
	{Name: "get", Reads: true, Params: []string{"name", "prop"}, FnArg: -1, Doc: "one prop's value (or a shared field's)",
		Do: func(c *Call) (any, error) {
			el, err := c.E.el(c.Owner, c.str(0))
			if err != nil {
				return nil, err
			}
			if _, ok := el.spec.Prop(c.str(1)); !ok {
				v, _, err := c.E.Field(c.Owner, c.str(0), c.str(1), nil)
				return v, err
			}
			return c.E.Prop(c.Owner, c.str(0), c.str(1))
		}},
	{Name: "props", Reads: true, Params: []string{"name"}, FnArg: -1, Doc: "every prop's effective value", Do: func(c *Call) (any, error) { return c.E.Props(c.Owner, c.str(0)) }},
	{Name: "info", Reads: true, Params: []string{"name"}, FnArg: -1, Doc: "kind, owner, parent and whether it is shown; nil when the name is free",
		Do: func(c *Call) (any, error) {
			el, ok := c.E.els[c.str(0)]
			if !ok {
				return nil, nil
			}
			if !c.E.w.mayTouch(c.Owner, el.Owner) {
				return map[string]any{"name": el.Name, "kind": el.Kind, "mine": false}, nil
			}
			return map[string]any{"name": el.Name, "kind": el.Kind, "owner": string(el.Owner), "parent": el.Parent,
				"shown": c.E.Shown(el.Name), "provider": el.Provider, "mine": el.Owner == c.Owner}, nil
		}},
	{Name: "delete", Params: []string{"name"}, FnArg: -1, Do: func(c *Call) (any, error) { return true, c.E.Delete(c.Owner, c.str(0)) }},
	{Name: "move", Params: []string{"name", "parent", "index"}, FnArg: -1, Doc: "into another container (\"\" the main area) at index (-1 the end)",
		Do: func(c *Call) (any, error) {
			return true, c.E.Move(c.Owner, c.str(0), c.str(1), int(c.num(2, -1)))
		}},
	{Name: "raise", Params: []string{"name"}, FnArg: -1, Do: func(c *Call) (any, error) { return true, c.E.Raise(c.Owner, c.str(0)) }},
	{Name: "lower", Params: []string{"name"}, FnArg: -1, Do: func(c *Call) (any, error) { return true, c.E.Lower(c.Owner, c.str(0)) }},
	{Name: "window", Params: []string{"name", "op", "arg"}, FnArg: -1,
		Doc: "a window element's dock, float, tab, untab, minimise, restore, lock, unlock, lockStyle, raise, lower, close",
		Do: func(c *Call) (any, error) {
			var arg ui.Value
			if len(c.Args) > 2 {
				arg = c.Args[2]
			}
			return true, c.E.Window(c.Owner, c.str(0), c.str(1), arg)
		}},
	{Name: "find", Reads: true, Params: []string{"query"}, FnArg: -1, Doc: "names matching {name, kind, owner, parent, within, selector} or a selector string",
		Do: func(c *Call) (any, error) {
			var q Query
			if s, ok := argAt(c.Args, 0).(string); ok {
				q.Selector = s
			} else {
				m := c.obj(0)
				str := func(k string) string { s, _ := m[k].(string); return s }
				q = Query{Name: str("name"), Kind: str("kind"), Owner: ui.Owner(str("owner")), Parent: str("parent"),
					Within: str("within"), Selector: str("selector")}
			}
			out, err := c.E.Find(c.Owner, q)
			if out == nil {
				out = []string{}
			}
			return out, err
		}},
	{Name: "tree", Reads: true, Params: []string{"name", "head"}, FnArg: -1, Doc: "the subtree with computed layout, props, fields and owners",
		Do: func(c *Call) (any, error) { return c.E.Tree(c.Owner, c.str(0), c.str(1)) }},
	{Name: "children", Reads: true, Params: []string{"name"}, FnArg: -1, Do: func(c *Call) (any, error) { return nonNil(c.E.Children(c.Owner, c.str(0))) }},
	{Name: "ancestors", Reads: true, Params: []string{"name"}, FnArg: -1, Do: func(c *Call) (any, error) { return nonNil(c.E.Ancestors(c.Owner, c.str(0))) }},
	{Name: "layout", Reads: true, Params: []string{"name", "head"}, FnArg: -1, Doc: "where it is on a head: x, y, width, height (px), col, row, cols, rows, shown",
		Do: func(c *Call) (any, error) { return c.E.Layout(c.Owner, c.str(0), c.str(1)) }},
	{Name: "gauge", Reads: true, Params: []string{"name", "head"}, FnArg: -1, Doc: "a gauge as drawn: frac, dir, text, fill box, terminal bar",
		Do: func(c *Call) (any, error) { return c.E.Gauge(c.Owner, c.str(0), c.str(1)) }},
	{Name: "elementsAt", Reads: true, Params: []string{"x", "y", "head"}, FnArg: -1, Doc: "the elements under a point (px), topmost first",
		Do: func(c *Call) (any, error) { return nonNil(c.E.At(c.Owner, c.str(2), c.num(0, 0), c.num(1, 0))) }},
	{Name: "update", Params: []string{"changes"}, FnArg: -1, Doc: "{{name=, props=}, ...} as one batch",
		Do: func(c *Call) (any, error) {
			l, _ := argAt(c.Args, 0).([]any)
			var ch []Change
			for _, v := range l {
				m, _ := v.(map[string]any)
				name, _ := m["name"].(string)
				props, _ := m["props"].(map[string]any)
				ch = append(ch, Change{Name: name, Props: props})
			}
			return true, c.E.Update(c.Owner, ch)
		}},
	{Name: "batch", Params: []string{"fn"}, FnArg: 0, Doc: "run fn with every change in it as one patch and one change event per element",
		Do: func(c *Call) (any, error) {
			if c.Fn == nil {
				return nil, errors.New("batch needs a function")
			}
			return true, c.E.Batch(func() error { return c.Fn() })
		}},
	{Name: "field", Reads: true, Params: []string{"name", "field", "path"}, FnArg: -1, Doc: "a shared field, or a value inside it at path",
		Do: func(c *Call) (any, error) {
			v, _, err := c.E.Field(c.Owner, c.str(0), c.str(1), c.path(2))
			return v, err
		}},
	{Name: "setField", Params: []string{"name", "field", "value", "path"}, FnArg: -1, Doc: "write a shared field (at path inside it)",
		Do: func(c *Call) (any, error) {
			var v ui.Value
			if len(c.Args) > 2 {
				v = c.Args[2]
			}
			return true, c.E.SetField(c.Owner, c.str(0), c.str(1), c.path(3), v, c.Lang)
		}},
	{Name: "fields", Reads: true, Params: []string{"name"}, FnArg: -1, Doc: "every shared field with its writer and language",
		Do: func(c *Call) (any, error) { return c.E.Fields(c.Owner, c.str(0)) }},
	{Name: "reserve", Params: []string{"sides"}, FnArg: -1, Doc: "keep {top=, right=, bottom=, left=} px of the main area free of game text for your main-area elements; no argument gives it back",
		Do: func(c *Call) (any, error) {
			m, ok := argAt(c.Args, 0).(map[string]any)
			if !ok && argAt(c.Args, 0) != nil {
				if l, isList := argAt(c.Args, 0).([]any); !isList || len(l) > 0 {
					return nil, errors.New("reserve takes {top, right, bottom, left} in px")
				}
			}
			var px [4]int
			for k, v := range m {
				i := slices.Index(reserveSides[:], k)
				f, isNum := v.(float64)
				if i < 0 || !isNum || !(f >= 0 && f <= maxReserve) {
					return nil, fmt.Errorf("reserve: %s must be one of top, right, bottom, left with 0 to %d px", k, maxReserve)
				}
				px[i] = int(f)
			}
			c.E.Reserve(c.Owner, px)
			return true, nil
		}},
	{Name: "saveLayout", Params: []string{"name", "elements"}, FnArg: -1, Doc: "save the caller's elements' layout under a name (default \"default\")",
		Do: func(c *Call) (any, error) { return true, c.E.SaveLayout(c.Owner, c.str(0), c.strs(1)) }},
	{Name: "loadLayout", Params: []string{"name", "create"}, FnArg: -1, Doc: "restore a saved layout; returns the names applied, nil when none is saved",
		Do: func(c *Call) (any, error) {
			create, _ := argAt(c.Args, 1).(bool)
			applied, ok, err := c.E.LoadLayout(c.Owner, c.str(0), create)
			if !ok || err != nil {
				return nil, err
			}
			return nonNil(applied, nil)
		}},
	{Name: "on", Params: []string{"name", "event", "fn"}, FnArg: 2, Doc: "subscribe to an element's event (\"*\" all; name \"\" every element); returns an id",
		Do: func(c *Call) (any, error) {
			if c.Fn == nil {
				return nil, errors.New("on needs a function")
			}
			fn := c.Fn
			return c.E.On(c.Owner, c.By, c.str(0), c.str(1), func(ev ElementEvent) { _ = fn(ev) })
		}},
	{Name: "off", Params: []string{"id"}, FnArg: -1, Do: func(c *Call) (any, error) {
		id := int(c.num(0, 0))
		if s := c.E.subs[id]; s == nil || s.by != c.By {
			return false, nil
		}
		c.E.Off(id)
		return true, nil
	}},
}

var reserveSides = [4]string{"top", "right", "bottom", "left"}

const maxReserve = 10000

func argAt(a []any, i int) any {
	if i < len(a) {
		return a[i]
	}
	return nil
}

func nonNil(s []string, err error) ([]string, error) {
	if s == nil {
		s = []string{}
	}
	return s, err
}

// APIOpNamed returns an op by its camelCase or snake_case name.
func APIOpNamed(name string) (APIOp, bool) {
	for _, op := range APIOps {
		if op.Name == name || LuaName(op.Name) == name {
			return op, true
		}
	}
	return APIOp{}, false
}

// LuaName is a camelCase name in Lua's snake_case ("elementsAt" -> "elements_at").
func LuaName(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Do runs an op for owner on a world's elements.
func Do(e *Elements, op APIOp, c Call) (any, error) {
	c.E = e
	return op.Do(&c)
}

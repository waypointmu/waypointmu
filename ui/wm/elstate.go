// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"slices"

	"github.com/waypointmu/waypointmu/ui"
)

// Element states, bindings and visibility events (SPEC 3.2 widgets; cairn's L3, L4 and L7).
//
// An element's "states" prop is a map of state name to property overrides. The four states are
// the ones a renderer knows: hover, down, focus and selected. A head reports which hold
// (Elements.SetState); while one holds, its overrides are applied to the element's drawn node
// and removed when it lets go. A button's own "state" prop (up or down) is its toggle, so it
// takes no overrides; a binding (Elements.Bind) makes that prop follow a data value.

// ElementStates are the state names an element's "state" map may use, in the order they apply.
var ElementStates = []string{"hover", "down", "focus", "selected"}

// ownsState reports whether the element's kind has a state prop of its own (a button's up/down).
func (el *Element) ownsState() bool {
	return slices.ContainsFunc(el.spec.Props, func(p PropSpec) bool { return p.Name == "state" })
}

// stateOverrides checks a "states" map: known state names, each with a map of props the kind
// takes, values checked as the props are.
func stateOverrides(el *Element, v ui.Value) (ui.Value, error) {
	m, ok := v.(map[string]ui.Value)
	if !ok {
		return nil, fmt.Errorf("wm: states must be a map of state name to property overrides")
	}
	out := map[string]ui.Value{}
	for name, ov := range m {
		if !slices.Contains(ElementStates, name) {
			return nil, fmt.Errorf("wm: state %q is not one of %v", name, ElementStates)
		}
		props, ok := ov.(map[string]ui.Value)
		if !ok {
			return nil, fmt.Errorf("wm: state %q: overrides must be a map of property to value", name)
		}
		clean := map[string]ui.Value{}
		for pn, pv := range props {
			if pn == "states" || pn == "state" {
				return nil, fmt.Errorf("wm: state %q: a state cannot override %s", name, pn)
			}
			nv, err := el.spec.check(pn, pv)
			if err != nil {
				return nil, fmt.Errorf("wm: state %q: %w", name, err)
			}
			clean[pn] = nv
		}
		out[name] = clean
	}
	return out, nil
}

// SetState marks a state of an element as holding or not (a head reports the pointer and focus).
// The element is drawn again at once.
func (e *Elements) SetState(owner ui.Owner, name, state string, on bool) error {
	el, err := e.native(owner, name)
	if err != nil {
		return err
	}
	if !slices.Contains(ElementStates, state) {
		return fmt.Errorf("wm: state %q is not one of %v", state, ElementStates)
	}
	if el.states[state] == on {
		return nil
	}
	if on {
		if el.states == nil {
			el.states = map[string]bool{}
		}
		el.states[state] = true
	} else {
		delete(el.states, state)
	}
	e.changed()
	return nil
}

// applyStates merges the overrides of the states that hold into a drawn node's props.
func (e *Elements) applyStates(el *Element, n *ui.Node) {
	ov, ok := el.Props["states"].(map[string]ui.Value)
	if !ok || el.ownsState() {
		return
	}
	for _, st := range ElementStates {
		if !el.states[st] {
			continue
		}
		props, _ := ov[st].(map[string]ui.Value)
		for pn, pv := range props {
			p, _ := el.spec.Prop(pn)
			key := pn
			if p.Widget != "" {
				key = p.Widget
			}
			if p.Widget == "-" {
				continue // the model's own prop: no node prop to override
			}
			if n.Props == nil {
				n.Props = map[string]ui.Value{}
			}
			n.Props[key] = pv
		}
	}
}

// Bind makes an element's prop follow a data source ("gmcp:...", "data:...", "var:...", "cmcp:..."
// or a computed "=expr"). The bound value is kept by the tree; each change raises a "change"
// event for the element with the prop named.
func (e *Elements) Bind(owner ui.Owner, name, prop, source string) error {
	el, err := e.native(owner, name)
	if err != nil {
		return err
	}
	if _, ok := el.spec.Prop(prop); !ok {
		return fmt.Errorf("wm: a %s has no property %q", el.Kind, prop)
	}
	path, err := e.w.SourcePath(owner, source)
	if err != nil {
		return err
	}
	if el.binds == nil {
		el.binds = map[string]string{}
	}
	el.binds[prop] = path
	e.changed()
	return nil
}

// treeUpdate hears every tree patch: a set of a bound prop on an element's node is a change of
// that property, reported once per value (a redraw that repeats a value is not a change).
func (e *Elements) treeUpdate(u ui.Update) {
	for _, p := range u.Patches {
		if p.Op != ui.OpSetProp || len(p.Node) < 3 || p.Node[:2] != "e:" {
			continue
		}
		el := e.els[string(p.Node)[2:]]
		if el == nil || el.binds[p.Prop] == "" {
			continue
		}
		if el.last == nil {
			el.last = map[string]ui.Value{}
		}
		if old, had := el.last[p.Prop]; had && equalValue(old, p.Value) {
			continue
		}
		el.last[p.Prop] = p.Value
		e.emit(ElementEvent{Name: "change", Element: el.Name, Kind: el.Kind, Props: []string{p.Prop}, Value: p.Value})
	}
}

// bindNode records an element's bindings on its drawn node (the tree evaluates them).
func bindNode(el *Element, n *ui.Node) {
	for prop, path := range el.binds {
		if n.Bind == nil {
			n.Bind = map[string]string{}
		}
		n.Bind[prop] = path
	}
}

// visibility raises show and hide when elements enter or leave the visible tree. It runs after
// each redraw; an element not seen before counts as hidden until it is shown.
func (e *Elements) visibility() {
	if e.shown == nil {
		e.shown = map[string]bool{}
	}
	names := sortedKeys(e.els)
	for _, name := range names {
		el := e.els[name]
		now := e.Shown(name)
		if now == e.shown[name] {
			continue
		}
		e.shown[name] = now
		ev := "hide"
		if now {
			ev = "show"
		}
		e.emit(ElementEvent{Name: ev, Element: name, Kind: el.Kind})
	}
	for name := range e.shown {
		if e.els[name] == nil {
			delete(e.shown, name)
		}
	}
}

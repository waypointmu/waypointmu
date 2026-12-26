// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"errors"
	"reflect"
	"slices"

	"github.com/waypointmu/waypointmu/ui"
)

// Changes compiles again and returns the patches that turn the last compiled tree into this one
// (what wpmu.ui._raw.patch takes). Empty when nothing shown has changed.
func (d *Doc) Changes() ([]ui.Patch, error) {
	if d.last == nil {
		return nil, errors.New("compile() first: changes() is what differs from it")
	}
	if d.version == d.lastAt {
		return []ui.Patch{}, nil
	}
	root, err := d.build()
	if err != nil {
		return nil, err
	}
	out := diff(d.last, root)
	d.last, d.lastAt = root, d.version
	return out, nil
}

// same reports whether b can be made of a by patches of its props, layout and children.
func same(a, b *ui.Node) bool {
	return a.ID == b.ID && a.Widget == b.Widget && reflect.DeepEqual(a.On, b.On)
}

func diff(a, b *ui.Node) []ui.Patch {
	if !same(a, b) {
		return []ui.Patch{{Op: ui.OpReplace, Node: a.ID, Sub: b.Clone()}}
	}
	// every removal goes first: a node that moved is never in the tree twice
	var removed, rest []ui.Patch
	var walk func(a, b *ui.Node)
	walk = func(a, b *ui.Node) {
		keys := make([]string, 0, len(a.Props)+len(b.Props))
		for k := range a.Props {
			keys = append(keys, k)
		}
		for k := range b.Props {
			if _, ok := a.Props[k]; !ok {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			if !reflect.DeepEqual(a.Props[k], b.Props[k]) {
				rest = append(rest, ui.Patch{Op: ui.OpSetProp, Node: b.ID, Prop: k, Value: b.Props[k]})
			}
		}
		if !reflect.DeepEqual(a.Layout, b.Layout) {
			l := b.Layout
			rest = append(rest, ui.Patch{Op: ui.OpSetLayout, Node: b.ID, Layout: &l})
		}
		kept := common(a.Children, b.Children)
		used := map[*ui.Node]bool{}
		for _, x := range kept {
			used[x] = true
		}
		for _, x := range a.Children {
			if !used[x] {
				removed = append(removed, ui.Patch{Op: ui.OpRemove, Node: x.ID})
			}
		}
		for i, y := range b.Children {
			if x := kept[y]; x != nil {
				walk(x, y)
			} else {
				rest = append(rest, ui.Patch{Op: ui.OpInsert, Node: b.ID, Index: i, Sub: y.Clone()})
			}
		}
	}
	walk(a, b)
	return append(removed, rest...)
}

// common pairs the children that stay in order (the longest such run of the same nodes).
func common(a, b []*ui.Node) map[*ui.Node]*ui.Node {
	at := map[ui.NodeID]int{}
	for i, x := range a {
		at[x.ID] = i
	}
	// longest increasing subsequence of the old places, in the new order
	var tails []int // indexes into b
	prev := make([]int, len(b))
	place := func(j int) int { return at[b[j].ID] }
	for j, y := range b {
		i, ok := at[y.ID]
		if !ok || !same(a[i], y) {
			continue
		}
		k, _ := slices.BinarySearchFunc(tails, i, func(t, v int) int { return place(t) - v })
		prev[j] = -1
		if k > 0 {
			prev[j] = tails[k-1]
		}
		if k == len(tails) {
			tails = append(tails, j)
		} else {
			tails[k] = j
		}
	}
	out := map[*ui.Node]*ui.Node{}
	if len(tails) > 0 {
		for j := tails[len(tails)-1]; j >= 0; j = prev[j] {
			out[b[j]] = a[at[b[j].ID]]
		}
	}
	return out
}

// Input records what the player put in a control, so that the script reads it and a later
// Changes does not take it for unchanged.
func (d *Doc) Input(id int, value any) error {
	n, err := d.node(id)
	if err != nil {
		return err
	}
	synced := d.version == d.lastAt
	var shown ui.Value
	switch v := value.(type) {
	case bool:
		if v && n.get("type") == "radio" {
			name := n.get("name")
			elements(d.body, func(o *node) bool {
				if o != n && o.tag == "input" && o.get("type") == "radio" && o.get("name") == name {
					d.removeAttr(o, "checked")
					synced = false
				}
				return true
			})
		}
		if v {
			if _, ok := n.attr("checked"); !ok {
				err = d.setAttr(n, "checked", "")
			}
		} else {
			d.removeAttr(n, "checked")
		}
		shown = v
	case string:
		err, shown = d.setValue(n, v), v
	case float64:
		err, shown = d.setValue(n, ui.Format(v)), v
	default:
		return nil
	}
	if err != nil || d.last == nil {
		return err
	}
	var find func(u *ui.Node) bool
	find = func(u *ui.Node) bool {
		for _, a := range u.On {
			if a.Args["node"] == float64(id) {
				if _, has := u.Props["value"]; has {
					u.Props["value"] = shown
					return true
				}
			}
		}
		return slices.ContainsFunc(u.Children, find)
	}
	if find(d.last) && synced {
		d.lastAt = d.version
	}
	return nil
}

func (d *Doc) setValue(n *node, v string) error {
	if n.tag == "select" {
		var err error
		elements(n, func(o *node) bool {
			if o.tag == "option" {
				if valueOf(o) == v {
					err = d.setAttr(o, "selected", "")
				} else {
					d.removeAttr(o, "selected")
				}
			}
			return err == nil
		})
		return err
	}
	return d.setAttr(n, "value", v)
}

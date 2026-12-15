// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"math"
)

// The mapview widget's scene: keyed lists of plain entries, drawn by the front end. A package sends
// the scene once and changes it with merge_prop patches.
const (
	MaxMapRooms     = 50000
	MaxMapLinks     = 150000
	MaxMapMarkers   = 5000
	MaxMapLabels    = 10000
	MaxMapHighlight = 10000
	MaxMapID        = 128
)

// mapLists are mapview's keyed list props and how many entries each may hold.
var mapLists = map[string]int{"rooms": MaxMapRooms, "links": MaxMapLinks, "markers": MaxMapMarkers, "labels": MaxMapLabels}

// validateMapview checks a mapview node's scene.
func validateMapview(n *Node) error {
	for prop, most := range mapLists {
		v, ok := n.Props[prop]
		if !ok || v == nil {
			continue
		}
		items, ok := v.([]Value)
		if !ok {
			continue // a binding or a wrong type: the catalogue's check reports the latter
		}
		if len(items) > most {
			return fmt.Errorf("ui: node %s: %d %s; a mapview holds at most %d", n.ID, len(items), prop, most)
		}
		seen := make(map[string]bool, len(items))
		for i, it := range items {
			m, _ := it.(map[string]Value)
			id, _ := m["id"].(string)
			if id == "" || len(id) > MaxMapID {
				return fmt.Errorf("ui: node %s: %s[%d] needs an id (a string of at most %d bytes)", n.ID, prop, i, MaxMapID)
			}
			if seen[id] {
				return fmt.Errorf("ui: node %s: %s has the id %q twice", n.ID, prop, id)
			}
			seen[id] = true
			for _, k := range [...]string{"x", "y", "z"} {
				if c, has := m[k]; has {
					if f, ok := c.(float64); !ok || math.IsNaN(f) || math.Abs(f) > 1e7 {
						return fmt.Errorf("ui: node %s: %s %q: %s must be a number within 1e7", n.ID, prop, id, k)
					}
				}
			}
		}
	}
	if h, ok := n.Props["highlight"].(map[string]Value); ok {
		if ids, _ := h["ids"].([]Value); len(ids) > MaxMapHighlight {
			return fmt.Errorf("ui: node %s: %d highlighted rooms; at most %d", n.ID, len(ids), MaxMapHighlight)
		}
	}
	return nil
}

// mergeKeyed applies a merge_prop value {set = [entries with an id], remove = [ids]} to a list
// prop: removals first, then each set entry replaces the entry with its id in place, or is appended.
func mergeKeyed(cur Value, change Value) (Value, error) {
	c, ok := change.(map[string]Value)
	if !ok {
		return nil, fmt.Errorf("ui: merge_prop takes {set, remove}")
	}
	list := func(name string) ([]Value, error) {
		switch v := c[name].(type) {
		case nil:
			return nil, nil
		case []Value:
			return v, nil
		case map[string]Value: // an empty Lua table
			if len(v) == 0 {
				return nil, nil
			}
		}
		return nil, fmt.Errorf("ui: merge_prop: %s must be a list", name)
	}
	set, err := list("set")
	if err != nil {
		return nil, err
	}
	remove, err := list("remove")
	if err != nil {
		return nil, err
	}
	old, ok := cur.([]Value)
	if !ok && cur != nil {
		return nil, fmt.Errorf("ui: merge_prop: the prop is not a list")
	}
	gone := make(map[string]bool, len(remove))
	for _, v := range remove {
		id, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("ui: merge_prop: remove takes ids")
		}
		gone[id] = true
	}
	out := make([]Value, 0, len(old)+len(set))
	at := make(map[string]int, len(old)+len(set))
	for _, v := range old {
		m, _ := v.(map[string]Value)
		id, _ := m["id"].(string)
		if gone[id] {
			continue
		}
		at[id] = len(out)
		out = append(out, v)
	}
	for _, v := range set {
		m, _ := v.(map[string]Value)
		id, _ := m["id"].(string)
		if id == "" {
			return nil, fmt.Errorf("ui: merge_prop: every set entry needs an id")
		}
		if i, ok := at[id]; ok {
			out[i] = cloneValue(v)
			continue
		}
		at[id] = len(out)
		out = append(out, cloneValue(v))
	}
	return out, nil
}

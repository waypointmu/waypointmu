// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"encoding/json"
	"strconv"
	"strings"
)

// set stores v at path, as Mudlet's parseJSON does: intermediate levels that are missing or not tables
// become empty tables; the last level is replaced, or merged one level deep when the package is a merge
// key and the old value is a table (Mudlet's __gmcp_merge_gmcp_sub_tables). A JSON null removes the key.
//
// Go keeps JSON objects and arrays apart where Lua has one table type: when merging, object into object
// merges by key and array into array by position; an object meeting an array is replaced.
func (x *sess) set(path []string, v any, merge bool) {
	t := x.tree
	for _, p := range path[:len(path)-1] {
		next, ok := t[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			t[p] = next
		}
		t = next
	}
	last := path[len(path)-1]
	if v == nil {
		delete(t, last)
		return
	}
	if merge {
		switch old := t[last].(type) {
		case map[string]any:
			if nv, ok := v.(map[string]any); ok {
				for k, val := range nv {
					old[k] = val
				}
				return
			}
		case []any:
			if nv, ok := v.([]any); ok {
				for i, val := range nv {
					if i < len(old) {
						old[i] = val
					} else {
						old = append(old, val)
					}
				}
				t[last] = old
				return
			}
		}
	}
	t[last] = v
}

// lookup walks a dotted path. Array elements are addressed 1-based, as Lua scripts see them.
func (x *sess) lookup(path string) (any, bool) {
	if path == "" {
		return x.tree, true
	}
	var cur any = x.tree
	for _, p := range strings.Split(path, ".") {
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[p]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 1 || i > len(c) {
				return nil, false
			}
			cur = c[i-1]
		default:
			return nil, false
		}
	}
	return cur, true
}

// Get returns the value at a dotted path ("Char.Vitals.hp"; array elements 1-based) as JSON.
func (s *State) Get(session, path string) (json.RawMessage, bool) {
	x := s.sessions[session]
	if x == nil {
		return nil, false
	}
	v, ok := x.lookup(path)
	if !ok {
		return nil, false
	}
	b, err := json.Marshal(v)
	return b, err == nil
}

// Tree returns a copy of the session's merged tree, for script bindings. Numbers are json.Number.
func (s *State) Tree(session string) map[string]any {
	x := s.sessions[session]
	if x == nil {
		return map[string]any{}
	}
	return deepCopy(x.tree).(map[string]any)
}

// Typed decodes the value at path into T.
func Typed[T any](s *State, session, path string) (T, error) {
	var out T
	raw, ok := s.Get(session, path)
	if !ok {
		return out, &PathError{Session: session, Path: path}
	}
	err := json.Unmarshal(raw, &out)
	return out, err
}

// PathError reports a path with no value.
type PathError struct{ Session, Path string }

func (e *PathError) Error() string { return "gmcp: no value at " + e.Path + " on " + e.Session }

func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, val := range t {
			m[k] = deepCopy(val)
		}
		return m
	case []any:
		a := make([]any, len(t))
		for i, val := range t {
			a[i] = deepCopy(val)
		}
		return a
	default:
		return v
	}
}

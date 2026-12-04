// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Shared custom fields (16 2.15): a field written on an element that is not a built-in property
// is kept on the Go object, so every language (and TF, by name) reads the same value. Plain data
// only: numbers, strings, booleans, lists and maps; an element stored in a field is a reference
// ({"$el": name}) each language turns into its own wrapper. Names starting with "_" are a
// wrapper's own (kept in its VM, never here). Each element holds at most FieldLimit bytes of
// fields, encoded; the writer of each field is recorded for DevTools.

// FieldLimit is the most encoded field data one element holds (16 7, open question 13: 64 KiB).
var FieldLimit = 64 << 10

// FieldInfo is one shared field with who last wrote it.
type FieldInfo struct {
	Value ui.Value `json:"value"`
	By    ui.Owner `json:"by"`
	Lang  string   `json:"lang,omitempty"` // lua | js | tf | go
}

// ErrFieldLimit is a field write over FieldLimit.
var ErrFieldLimit = errors.New("wm: an element's shared fields are limited")

// ElementRef is how an element stored in a field (or crossing between languages) is written.
func ElementRef(name string) ui.Value { return map[string]ui.Value{"$el": name} }

// RefName reports whether v is an element reference, and to which element.
func RefName(v ui.Value) (string, bool) {
	m, ok := v.(map[string]ui.Value)
	if !ok || len(m) != 1 {
		return "", false
	}
	s, ok := m["$el"].(string)
	return s, ok
}

func checkFieldName(el *Element, field string) error {
	switch {
	case field == "":
		return errors.New("wm: a field needs a name")
	case strings.HasPrefix(field, "_"):
		return fmt.Errorf("wm: %q starts with _: a wrapper's own field stays in its language", field)
	}
	if _, builtin := el.spec.Prop(field); builtin {
		return fmt.Errorf("wm: %q is a property of a %s, not a field", field, el.Kind)
	}
	return nil
}

// SetField writes a shared field at a path inside it (path empty: the whole field; a string
// key into a map, an int index into a list, made as needed; a nil value removes). lang names the
// writer's language for DevTools.
func (e *Elements) SetField(owner ui.Owner, name, field string, path []any, v ui.Value, lang string) error {
	el, err := e.el(owner, name)
	if err != nil {
		return err
	}
	if err := checkFieldName(el, field); err != nil {
		return err
	}
	nv, err := ui.Norm(v)
	if err != nil {
		return fmt.Errorf("wm: field %s: %w (plain data only)", field, err)
	}
	if err := checkRefs(e, nv); err != nil {
		return err
	}
	cur := el.fields[field].Value
	next := nv
	if len(path) > 0 {
		next, err = setPath(cloneValue(cur), path, nv)
		if err != nil {
			return fmt.Errorf("wm: field %s: %w", field, err)
		}
	}
	fields := map[string]FieldInfo{}
	for k, f := range el.fields {
		fields[k] = f
	}
	if next == nil {
		if _, had := fields[field]; !had {
			return nil
		}
		delete(fields, field)
	} else {
		if old, had := fields[field]; had && equalValue(old.Value, next) {
			return nil
		}
		fields[field] = FieldInfo{Value: next, By: owner, Lang: lang}
	}
	if size := fieldsSize(fields); size > FieldLimit {
		return fmt.Errorf("%w to %d bytes each (this write makes %d)", ErrFieldLimit, FieldLimit, size)
	}
	el.fields = fields
	e.emit(ElementEvent{Name: "change", Element: name, Kind: el.Kind, Fields: []string{field}, By: owner})
	return nil
}

func fieldsSize(fs map[string]FieldInfo) int {
	n := 0
	for k, f := range fs {
		b, _ := json.Marshal(f.Value)
		n += len(k) + len(b)
	}
	return n
}

func checkRefs(e *Elements, v ui.Value) error {
	if n, ok := RefName(v); ok {
		if _, exists := e.els[n]; !exists {
			return fmt.Errorf("%w: %q (a field refers to elements that exist)", ErrNoElement, n)
		}
		return nil
	}
	switch x := v.(type) {
	case map[string]ui.Value:
		for _, c := range x {
			if err := checkRefs(e, c); err != nil {
				return err
			}
		}
	case []ui.Value:
		for _, c := range x {
			if err := checkRefs(e, c); err != nil {
				return err
			}
		}
	}
	return nil
}

func cloneValue(v ui.Value) ui.Value {
	switch x := v.(type) {
	case map[string]ui.Value:
		m := make(map[string]ui.Value, len(x))
		for k, c := range x {
			m[k] = cloneValue(c)
		}
		return m
	case []ui.Value:
		s := make([]ui.Value, len(x))
		for i, c := range x {
			s[i] = cloneValue(c)
		}
		return s
	}
	return v
}

// setPath sets v at path inside root (maps made for string keys, lists grown for int keys).
func setPath(root ui.Value, path []any, v ui.Value) (ui.Value, error) {
	if len(path) == 0 {
		return v, nil
	}
	switch k := path[0].(type) {
	case string:
		m, ok := root.(map[string]ui.Value)
		if root == nil {
			m, ok = map[string]ui.Value{}, true
		}
		if !ok {
			return nil, fmt.Errorf("%q indexes a %T", k, root)
		}
		c, err := setPath(m[k], path[1:], v)
		if err != nil {
			return nil, err
		}
		if c == nil {
			delete(m, k)
		} else {
			m[k] = c
		}
		return m, nil
	case int:
		s, ok := root.([]ui.Value)
		if root == nil {
			s, ok = []ui.Value{}, true
		}
		if !ok {
			return nil, fmt.Errorf("index %d into a %T", k, root)
		}
		if k < 0 || k > len(s) || k > 1<<16 {
			return nil, fmt.Errorf("index %d out of range (length %d)", k, len(s))
		}
		if k == len(s) {
			s = append(s, nil)
		}
		c, err := setPath(s[k], path[1:], v)
		if err != nil {
			return nil, err
		}
		s[k] = c
		return s, nil
	}
	return nil, fmt.Errorf("a path step is a string or an int, not %T", path[0])
}

// Field reads a shared field, or a value inside it at path; false when there is none.
func (e *Elements) Field(owner ui.Owner, name, field string, path []any) (ui.Value, bool, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return nil, false, err
	}
	f, ok := el.fields[field]
	if !ok {
		return nil, false, nil
	}
	v := f.Value
	for _, step := range path {
		switch k := step.(type) {
		case string:
			m, ok := v.(map[string]ui.Value)
			if !ok {
				return nil, false, nil
			}
			if v, ok = m[k]; !ok {
				return nil, false, nil
			}
		case int:
			s, ok := v.([]ui.Value)
			if !ok || k < 0 || k >= len(s) {
				return nil, false, nil
			}
			v = s[k]
		default:
			return nil, false, fmt.Errorf("wm: a path step is a string or an int, not %T", step)
		}
	}
	return cloneValue(v), true, nil
}

// Fields lists an element's shared fields with their writers, by name.
func (e *Elements) Fields(owner ui.Owner, name string) (map[string]FieldInfo, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return nil, err
	}
	out := make(map[string]FieldInfo, len(el.fields))
	for k, f := range el.fields {
		out[k] = FieldInfo{Value: cloneValue(f.Value), By: f.By, Lang: f.Lang}
	}
	return out, nil
}

func fieldNames(el *Element) []string {
	out := make([]string, 0, len(el.fields))
	for k := range el.fields {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

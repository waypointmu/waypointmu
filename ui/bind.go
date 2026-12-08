// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"strconv"
	"strings"
)

// Path is a parsed data path. Grammar (docs/design/03-go-client-api.md, ui.Bind):
//
//	@root.a.b.c          walk maps by key, lists by index
//	@root.Pkg.Name:x.y   package form: "Pkg.Name" is one key (dots included), then x.y
//
// Bindings are paths only. They are evaluated natively, with no script call per value;
// a richer expression language can be added later without changing the binding API.
type Path struct {
	Root string
	Keys []string
}

// ParsePath parses a binding path.
func ParsePath(s string) (Path, error) {
	rest, ok := strings.CutPrefix(s, "@")
	if !ok || rest == "" {
		return Path{}, fmt.Errorf("ui: data path %q must start with @root", s)
	}
	root, rest, _ := strings.Cut(rest, ".")
	if root == "" {
		return Path{}, fmt.Errorf("ui: data path %q has no root", s)
	}
	p := Path{Root: root}
	if rest == "" {
		return p, nil
	}
	if pkg, field, ok := strings.Cut(rest, ":"); ok {
		if pkg == "" {
			return Path{}, fmt.Errorf("ui: data path %q: empty key before ':'", s)
		}
		p.Keys = append(p.Keys, pkg)
		rest = field
		if rest == "" {
			return p, nil
		}
	}
	for k := range strings.SplitSeq(rest, ".") {
		if k == "" {
			return Path{}, fmt.Errorf("ui: data path %q has an empty segment", s)
		}
		p.Keys = append(p.Keys, k)
	}
	return p, nil
}

// Eval walks v along the path's keys; ok is false when something on the way is missing.
func (p Path) Eval(v Value) (Value, bool) {
	for _, k := range p.Keys {
		switch x := v.(type) {
		case map[string]Value:
			e, ok := x[k]
			if !ok {
				return nil, false
			}
			v = e
		case []Value:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, true
}

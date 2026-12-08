// SPDX-License-Identifier: GPL-3.0-or-later

// Package mergepatch is JSON Merge Patch (RFC 7386) over generic JSON values (map[string]any,
// []any, float64, string, bool, nil), as the GNext data plane applies it.
package mergepatch

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Decode parses one JSON value. Numbers become float64; a number outside float64's range is an
// error, so every number is finite.
func Decode(raw []byte) (any, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("data: trailing JSON")
	}
	return v, nil
}

// MergePatch applies an RFC 7386 merge patch to target and returns the result. Neither
// argument is modified; unchanged subtrees are shared with target.
//
// Objects merge recursively, a null value deletes the key, arrays and scalars replace, and a
// non-object patch replaces the target outright.
func MergePatch(target, patch any) any {
	p, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	t, _ := target.(map[string]any)
	out := make(map[string]any, len(t)+len(p))
	for k, v := range t {
		out[k] = v
	}
	for k, v := range p {
		if v == nil {
			delete(out, k)
			continue
		}
		out[k] = MergePatch(out[k], v)
	}
	return out
}

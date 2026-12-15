// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The hand-built JSON means what encoding/json's means for every value the hot path sends.
func TestAppendJSONSameMeaning(t *testing.T) {
	vals := []any{
		nil, "", "plain", "quo\"te \\ back\nnl\ttab\rcr \x01 ctl <b>&</b>", "é ü 日本     end", "bad \xff utf8",
		true, 7, int64(-3), 2.5, []string{"a", "b\n"}, []string(nil), []any{"x", 1.0, nil, []any{}},
		map[string]string{"b": "2", "a": "1"}, map[string]string(nil),
		map[string]any{"line": "l", "groups": []string{"g"}, "named": map[string]string{"k": "v"}, "n": 3.5},
	}
	for _, v := range vals {
		got, err := appendJSONValue(nil, v)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal(v)
		var g, w any
		if err := json.Unmarshal(got, &g); err != nil {
			t.Fatalf("%#v: invalid JSON %q: %v", v, got, err)
		}
		_ = json.Unmarshal(want, &w)
		if !reflect.DeepEqual(g, w) {
			t.Errorf("%#v: got %s, want %s", v, got, want)
		}
	}
}


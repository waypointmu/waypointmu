// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"reflect"
	"testing"
)

func TestParseText(t *testing.T) {
	for in, want := range map[string]Args{
		`a b`:                   {"a", "b"},
		`1 true null x`:         {1.0, true, nil, "x"},
		`"two words" 5`:         {"two words", 5.0},
		`{"k": [1, 2]} z`:       {map[string]any{"k": []any{1.0, 2.0}}, "z"},
		`["a", 1]`:              {"a", 1.0},
		`"5"`:                   {"5"},
		``:                      nil,
		`path/with.dots 1.5 -3`: {"path/with.dots", 1.5, -3.0},
	} {
		got, err := ParseText(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %#v %v, want %#v", in, got, err, want)
		}
	}
	for _, bad := range []string{`"open`, `{"a": 1`, `{bad}`} {
		if _, err := ParseText(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestFormatResultAndHelp(t *testing.T) {
	if FormatResult(nil) != "" || FormatResult("x") != "x" || FormatResult(true) != "true" || FormatResult(map[string]any{"a": 1.0}) != `{"a":1}` {
		t.Fatal("FormatResult")
	}
	if h := HelpText(); len(h) < 200 {
		t.Fatalf("help: %q", h)
	}
}

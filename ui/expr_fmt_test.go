// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"reflect"
	"testing"
)

// evalExpr evaluates src with the given names.
func evalExpr(t *testing.T, src string, names map[string]Value) Value {
	t.Helper()
	e, err := ParseExpr(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return e.Eval(func(n string) (Value, bool) { v, ok := names[n]; return v, ok })
}

func TestExprTextFormatters(t *testing.T) {
	names := map[string]Value{
		"pct": 92.0, "n": nil, "s": "", "txt": "abc", "nan": "NaN", "neg": -3.5, "big": 999.96, "huge": 1e15, "e18": 1e18,
		"numstr": " 41.5 ", "list": []Value{1.0}, "none": []Value{}, "obj": map[string]Value{"a": 1.0},
		"empty": map[string]Value{}, "zero": 0.0, "no": false,
	}
	cases := []struct {
		src  string
		want Value
	}{
		// fmt: n decimals, default 0, half away from zero at 0, text for non-numbers, "" for missing
		{"fmt(pct)", "92"},
		{"fmt(pct, 0)", "92"},
		{"fmt(pct, 2)", "92.00"},
		{"fmt(2.5)", "3"},
		{"fmt(0.5)", "1"},
		{"fmt(neg, 0)", "-4"},
		{"fmt(neg, 1)", "-3.5"},
		{"fmt(-0.4)", "0"},
		{"fmt(big, 0)", "1000"},
		{"fmt(big, 1)", "1000.0"},
		{"fmt(big, 2)", "999.96"},
		{"fmt(huge, 0)", "1000000000000000"},
		{"fmt(numstr, 1)", "41.5"},
		{"fmt(n)", ""},
		{"fmt(s)", ""},
		{"fmt(txt)", "abc"},
		{"fmt(nan, 1)", "NaN"},
		{"fmt(true)", "true"},
		{"fmt(1.005, 2)", "1.00"},
		{"fmt(pct, 99)", "92.00000000000000000000"},
		// si: powers of 1000, one decimal, trailing .0 dropped, "value prefix+unit"
		{"si(6400000000, 'W')", "6.4 GW"},
		{"si(150, 'W')", "150 W"},
		{"si(1500, 'm')", "1.5 km"},
		{"si(1000, 'm')", "1 km"},
		{"si(0, 'W')", "0 W"},
		{"si(neg, 'W')", "-3.5 W"},
		{"si(-6400000000, 'W')", "-6.4 GW"},
		{"si(big, 'W')", "1 kW"},
		{"si(999.94, 'W')", "999.9 W"},
		{"si(-999960, 'W')", "-1 MW"},
		{"si(huge, 'm')", "1 Pm"},
		{"si(e18, 'm')", "1000 Pm"},
		{"si(2500000, '')", "2.5 M"},
		{"si(12)", "12 "},
		{"si(n, 'W')", ""},
		{"si(s, 'W')", ""},
		{"si(txt, 'W')", "abc"},
		{"si(nan, 'W')", "NaN"},
		// has: false for null, "", empty list/map; true otherwise (0 and false count as present)
		{"has(n)", false},
		{"has(s)", false},
		{"has(none)", false},
		{"has(empty)", false},
		{"has(list)", true},
		{"has(obj)", true},
		{"has(txt)", true},
		{"has(zero)", true},
		{"has(no)", true},
		{"has(missing)", false},
		// coalesce: the first non-null
		{"coalesce(n, 7)", 7.0},
		{"coalesce(n, s, 'x')", ""},
		{"coalesce(n, n)", nil},
		{"coalesce(zero, 5)", 0.0},
		{"coalesce(pct)", 92.0},
		// the filters cairn emits for `SHLD {..|%d|default:-}%`
		{"'SHLD ' + (fmt(n, 0) == null || fmt(n, 0) == '' ? '-' : fmt(n, 0)) + '%'", "SHLD -%"},
		{"'SHLD ' + (fmt(pct, 0) == null || fmt(pct, 0) == '' ? '-' : fmt(pct, 0)) + '%'", "SHLD 92%"},
	}
	for _, c := range cases {
		got := evalExpr(t, c.src, names)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s = %#v, want %#v", c.src, got, c.want)
		}
	}
}

func TestExprFunctionsList(t *testing.T) {
	got := ExprFunctions()
	want := []string{"abs", "ceil", "coalesce", "floor", "fmt", "has", "len", "max", "min", "pct", "round", "si", "str", "upper", "lower"}
	have := map[string]bool{}
	for _, f := range got {
		have[f] = true
	}
	for _, f := range want {
		if !have[f] {
			t.Errorf("ExprFunctions misses %s: %v", f, got)
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i-1] >= got[i] {
			t.Fatalf("not sorted: %v", got)
		}
	}
	if _, err := ParseExpr("nosuch(1)"); err == nil {
		t.Error("an unknown function must still be a parse error")
	}
}

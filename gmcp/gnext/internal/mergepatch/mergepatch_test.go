// SPDX-License-Identifier: GPL-3.0-or-later

package mergepatch

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func j(s string) any {
	v, err := Decode([]byte(s))
	if err != nil {
		panic(err)
	}
	return v
}

// The test cases of RFC 7386 appendix A.
func TestMergePatchRFC7386(t *testing.T) {
	cases := [][3]string{
		{`{"a":"b"}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"b"}`, `{"b":"c"}`, `{"a":"b","b":"c"}`},
		{`{"a":"b"}`, `{"a":null}`, `{}`},
		{`{"a":"b","b":"c"}`, `{"a":null}`, `{"b":"c"}`},
		{`{"a":["b"]}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"c"}`, `{"a":["b"]}`, `{"a":["b"]}`},
		{`{"a":{"b":"c"}}`, `{"a":{"b":"d","c":null}}`, `{"a":{"b":"d"}}`},
		{`{"a":[{"b":"c"}]}`, `{"a":[1]}`, `{"a":[1]}`},
		{`["a","b"]`, `["c","d"]`, `["c","d"]`},
		{`{"a":"b"}`, `["c"]`, `["c"]`},
		{`{"a":"foo"}`, `null`, `null`},
		{`{"a":"foo"}`, `"bar"`, `"bar"`},
		{`{"e":null}`, `{"a":1}`, `{"e":null,"a":1}`},
		{`[1,2]`, `{"a":"b","c":null}`, `{"a":"b"}`},
		{`{}`, `{"a":{"bb":{"ccc":null}}}`, `{"a":{"bb":{}}}`},
	}
	for i, c := range cases {
		got := MergePatch(j(c[0]), j(c[1]))
		if !reflect.DeepEqual(got, j(c[2])) {
			gb, _ := json.Marshal(got)
			t.Errorf("case %d: %s + %s = %s, want %s", i, c[0], c[1], gb, c[2])
		}
	}
}

func TestMergePatchDoesNotMutate(t *testing.T) {
	target := j(`{"a":{"b":1},"keep":{"x":1}}`)
	before, _ := json.Marshal(target)
	out := MergePatch(target, j(`{"a":{"b":2,"c":3},"z":null}`))
	after, _ := json.Marshal(target)
	if string(before) != string(after) {
		t.Fatal("target modified")
	}
	// untouched subtrees are shared
	if fmt.Sprintf("%p", out.(map[string]any)["keep"]) != fmt.Sprintf("%p", target.(map[string]any)["keep"]) {
		t.Error("untouched subtree was copied")
	}
}

func TestDecodeRejects(t *testing.T) {
	for _, s := range []string{`{"a":1e999}`, `{} {}`, `{`} {
		if _, err := Decode([]byte(s)); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
}

func FuzzMergePatch(f *testing.F) {
	f.Add(`{"a":{"b":1}}`, `{"a":{"c":null}}`)
	f.Fuzz(func(t *testing.T, a, b string) {
		ta, err1 := Decode([]byte(a))
		pb, err2 := Decode([]byte(b))
		if err1 != nil || err2 != nil || len(a)+len(b) > 4000 || strings.Count(a+b, "[")+strings.Count(a+b, "{") > 200 {
			return
		}
		before, _ := json.Marshal(ta)
		out := MergePatch(ta, pb)
		after, _ := json.Marshal(ta)
		if string(before) != string(after) {
			t.Fatal("target mutated")
		}
		if p, ok := pb.(map[string]any); ok {
			o, _ := out.(map[string]any)
			for k, v := range p {
				if v == nil {
					if _, still := o[k]; still {
						t.Fatalf("key %q survived a null patch", k)
					}
				}
			}
		}
	})
}

func BenchmarkMergePatchContacts(b *testing.B) {
	contacts := map[string]any{}
	for i := 0; i < 1000; i++ {
		contacts[fmt.Sprint(i)] = map[string]any{"cid": float64(i), "name": "x", "distance_m": 1e6, "bearing": map[string]any{"az": 10.0, "mark": 2.0}}
	}
	doc := any(map[string]any{"contacts": contacts})
	patch := j(`{"contacts":{"500":{"distance_m":123456.0},"501":null}}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = MergePatch(doc, patch)
	}
}

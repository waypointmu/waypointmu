// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"
)

func TestInspect(t *testing.T) {
	r, _ := newRT(t, Options{})
	res := r.Inspect("w1", "1 + 1, 'x'")
	if res.Error != nil || len(res.Values) != 2 || res.Values[0].Text != "2" || res.Values[1].Text != `"x"` {
		t.Fatalf("%+v", res)
	}
	// statements keep their state in the console environment
	if res := r.Inspect("w1", "t = {10, 20, name = 'bob', sub = {deep = true}}; t.self = t"); res.Error != nil || len(res.Values) != 0 {
		t.Fatalf("%+v", res)
	}
	res = r.Inspect("w1", "t")
	v := res.Values[0]
	if res.Error != nil || v.Type != "table" || len(v.Children) != 5 {
		t.Fatalf("%+v", res)
	}
	keys := []string{}
	for _, c := range v.Children {
		keys = append(keys, c.Key)
	}
	if strings.Join(keys, ",") != "1,2,name,self,sub" || v.Children[3].Value.Text != "[circular]" || v.Children[4].Value.Children[0].Value.Text != "true" {
		t.Fatalf("%v %+v", keys, v)
	}
	res = r.Inspect("w1", "function f() error('boom') end f()")
	if res.Error == nil || !strings.Contains(res.Error.Message, "boom") || len(res.Error.Stack) == 0 {
		t.Fatalf("%+v", res.Error)
	}
	if res := r.Inspect("w1", "f"); !strings.HasPrefix(res.Values[0].Text, "function console:") {
		t.Fatalf("%+v", res)
	}
	if res := r.Inspect("w1", "this is not lua"); res.Error == nil {
		t.Fatal("syntax error not reported")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestCMCPExprConformance runs cmcp conformance/expr.json (a pinned copy in testdata) against the
// CMCP dialect: every value, its JSON type, and every load-time rejection.
func TestCMCPExprConformance(t *testing.T) {
	b, err := os.ReadFile("testdata/cmcp-expr.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Vectors []struct {
			Name   string           `json:"name"`
			Expr   string           `json:"expr"`
			Value  json.RawMessage  `json:"value"`
			Error  bool             `json:"error"`
			Data   map[string]Value `json:"data"`
			Scopes map[string]Value `json:"scopes"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Vectors) < 50 {
		t.Fatalf("only %d vectors", len(f.Vectors))
	}
	for _, v := range f.Vectors {
		e, err := ParseCMCPExpr(v.Expr)
		if v.Error {
			if err == nil {
				t.Errorf("%s: %q should be rejected", v.Name, v.Expr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", v.Name, err)
			continue
		}
		got := e.Eval(CMCPEnv{
			Ref: func(pkg string) Value { return v.Data[pkg] },
			Local: func(name string) (Value, bool) {
				x, ok := v.Scopes[name]
				return x, ok
			},
		})
		var want Value
		_ = json.Unmarshal(v.Value, &want)
		if !reflect.DeepEqual(norm(got), want) {
			t.Errorf("%s: %q = %#v, want %#v", v.Name, v.Expr, got, want)
		}
	}
}

func norm(v Value) Value {
	b, _ := json.Marshal(v)
	var out Value
	_ = json.Unmarshal(b, &out)
	return out
}

func TestCMCPBindingInTree(t *testing.T) {
	tr := NewTrees(Options{})
	root := &Node{ID: "r", Widget: "box", Children: []*Node{
		{ID: "l", Widget: "label", Bind: map[string]string{"text": "=cmcp:'Hull ' + fmt(pct(@Space.Damage.Stat:hull.cur, @Space.Damage.Stat:hull.max), 0) + '% ' + $ui.mode"},
			Props: map[string]Value{"scope": map[string]Value{"$ui": "@screen.ui"}}},
	}}
	id, err := tr.Mount("x", "s", Surface{Kind: "screen"}, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.SetData("x", "s", "screen", map[string]Value{"ui": map[string]Value{"mode": "OPS"}}); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetData("x", "s", "cmcp", map[string]Value{"Space.Damage.Stat": map[string]Value{"hull": map[string]Value{"cur": 806.16, "max": 875.0}}}); err != nil {
		t.Fatal(err)
	}
	var lbl *Node
	for _, s := range tr.Snapshot("s").Trees {
		if s.ID == id {
			lbl = s.Root.Children[0]
		}
	}
	if lbl == nil || lbl.Props["text"] != "Hull 92% OPS" {
		t.Fatalf("label %+v", lbl)
	}
	if _, err := tr.Mount("x", "s", Surface{Kind: "screen"}, &Node{ID: "bad", Widget: "label", Bind: map[string]string{"text": "=cmcp:system('ls')"}}); err == nil {
		t.Fatal("a binding that does not parse must be refused at mount")
	}
}

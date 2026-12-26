// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"strings"
	"testing"
)

// Package input is untrusted: what a template may cost is bounded.

type obj = map[string]any

func compileFails(t *testing.T, want string, src any) {
	t.Helper()
	if _, err := Compile(src); err == nil || !strings.Contains(err.Error(), want) {
		s := fmt.Sprint(err)
		t.Errorf("want %q, got %.200s", want, s)
	}
}

// chain is components c0..c(n-1), each using the next with its prop read rep times.
func chain(n, rep int, value string) obj {
	comps := obj{}
	for i := range n {
		view := obj{"widget": "label", "props": obj{"text": "{a}"}}
		if i+1 < n {
			view = obj{"widget": fmt.Sprintf("c%d", i+1), "props": obj{"a": strings.Repeat("{a}", rep)}}
		}
		comps[fmt.Sprintf("c%d", i)] = obj{"props": obj{"a": ""}, "view": view}
	}
	return obj{"components": comps, "view": obj{"widget": "c0", "props": obj{"a": value}}}
}

func TestCompileLimits(t *testing.T) {
	// an expression deep enough to overflow the Go stack is refused, not parsed
	for _, src := range []string{strings.Repeat("(", 4<<20), strings.Repeat("!", 4<<20), "1" + strings.Repeat("+1", 1<<20)} {
		if _, err := ParseExpr(src); err == nil {
			t.Errorf("an expression of %d bytes was taken", len(src))
		}
	}
	// fixed text doubling through components stops at the text limit
	n, err := Compile(chain(16, 8, strings.Repeat("x", 100)))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(n.Props["text"].(string)); got != maxExprText {
		t.Errorf("text of %d bytes", got)
	}
	compileFails(t, "grows too large", chain(16, 8, "{gmcp.a}"))
	compileFails(t, "holes", obj{"widget": "label", "props": obj{"text": strings.Repeat("{gmcp.a}", 1000)}})
	// components that make no nodes still count
	comps := obj{"c5": obj{"view": obj{"widget": "fragment"}}}
	for i := range 5 {
		var kids []any
		for range 40 {
			kids = append(kids, obj{"widget": fmt.Sprintf("c%d", i+1)})
		}
		comps[fmt.Sprintf("c%d", i)] = obj{"view": obj{"widget": "fragment", "children": kids}}
	}
	compileFails(t, "once its components are expanded", obj{"components": comps, "view": obj{"widget": "c0"}})
}

func mountList(t *testing.T, src obj, items []any) (*Trees, string) {
	t.Helper()
	n, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTrees(Options{})
	id, err := tr.Mount("u", "s", Surface{Kind: "panel"}, n)
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.SetData("e", "s", "gmcp", obj{"l": items}); err != nil {
		t.Fatal(err)
	}
	return tr, id
}

func TestEachLimits(t *testing.T) {
	// an entry's id that looks like a numbered duplicate
	tr, id := mountList(t, obj{"widget": "each", "props": obj{"in": "gmcp.l"}, "children": []any{obj{"widget": "label", "props": obj{"text": "x"}}}},
		[]any{obj{"id": "a"}, obj{"id": "a~1"}, obj{"id": "a"}})
	ts, _ := tr.Tree(id)
	if err := checkIDs(ts.Root); err != nil {
		t.Error(err)
	}
	// a full list leaves room for the nodes around it: the tree can still be patched
	items := make([]any, maxEachItems)
	for i := range items {
		items[i] = float64(i)
	}
	var row []any
	for range 12 {
		row = append(row, obj{"widget": "label", "props": obj{"text": "{item}"}})
	}
	tr, id = mountList(t, obj{"widget": "col", "children": []any{obj{"widget": "label", "id": "head", "props": obj{"text": "h"}},
		obj{"widget": "each", "props": obj{"in": "gmcp.l"}, "children": []any{obj{"widget": "row", "children": row}}}}}, items)
	if err := tr.Apply(id, []Patch{{Op: OpSetProp, Node: "head", Prop: "text", Value: "t"}}); err != nil {
		t.Error(err)
	}
	// an inner list's template is copied for every entry: bounded too
	var big []any
	for range 4900 {
		big = append(big, obj{"widget": "label", "props": obj{"text": "x"}})
	}
	tr, id = mountList(t, obj{"widget": "each", "props": obj{"in": "gmcp.l"}, "children": []any{obj{"widget": "row", "children": []any{
		obj{"widget": "each", "props": obj{"in": "gmcp.none"}, "children": big}}}}}, items)
	if got := tr.NodeCount(id); got > 100 {
		t.Errorf("%d nodes: every entry copied the inner template", got)
	}
}

func TestNotFinite(t *testing.T) {
	n, err := Compile(obj{"widget": "label", "props": obj{"text": "x"}, "bind": obj{"show_if": "=gmcp.a * gmcp.a"}})
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTrees(Options{})
	id, _ := tr.Mount("u", "s", Surface{Kind: "panel"}, n)
	tr.SetData("e", "s", "gmcp", obj{"a": 1e200})
	ts, _ := tr.Tree(id)
	if v, ok := ts.Root.Props["show_if"]; ok {
		t.Errorf("show_if = %v", v)
	}
	r, err := Solve(&Node{ID: "r", Widget: "row", Layout: Layout{Dir: "row"}, Children: []*Node{
		{ID: "a", Widget: "label", Layout: Layout{Grow: 1e308}}, {ID: "b", Widget: "label", Layout: Layout{Grow: 1e308}}}}, 80, 24, Metrics{}, "tui")
	if err != nil {
		t.Fatal(err)
	}
	if w := r["a"].W; w != 40 {
		t.Errorf("width %v", w)
	}
}

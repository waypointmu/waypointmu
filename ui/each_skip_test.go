// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "testing"

// A list is made again only when what it lists changes: a game's other messages cost nothing.
func TestEachUnchangedListIsKept(t *testing.T) {
	n, err := Compile(obj{"widget": "each", "id": "o", "props": obj{"in": "gmcp.l"}, "children": []any{obj{"widget": "col", "children": []any{
		obj{"widget": "label", "props": obj{"text": "{item.name} {gmcp.hp}"}},
		obj{"widget": "each", "props": obj{"in": "gmcp.inner"}, "children": []any{obj{"widget": "label", "props": obj{"text": "{item}"}}}},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTrees(Options{})
	var patches []Patch
	tr.Subscribe(func(u Update) { patches = append(patches, u.Patches...) })
	id, err := tr.Mount("u", "s", Surface{Kind: "panel"}, n)
	if err != nil {
		t.Fatal(err)
	}
	var list []any
	for range 500 {
		list = append(list, obj{"name": "a"})
	}
	data := obj{"l": list[:2], "inner": []any{"x"}, "hp": 1.0}
	set := func() {
		patches = nil
		if err := tr.SetData("e", "s", "gmcp", data); err != nil {
			t.Fatal(err)
		}
	}
	text := func(node NodeID) Value {
		ts, _ := tr.Tree(id)
		x, _ := find(ts.Root, node)
		if x == nil {
			return nil
		}
		return x.Props["text"]
	}
	set()
	data["hp"] = 2.0
	set()
	if got := text("o.0.1"); got != "a 2" {
		t.Errorf("a binding in a kept list: %v (%v)", got, patches)
	}
	data["inner"] = []any{"x", "y"}
	set()
	// the inner list of an unchanged outer one still follows its data
	ts, _ := tr.Tree(id)
	labels := 0
	walk(ts.Root, nil, func(x, _ *Node) bool {
		if x.Props["text"] == "y" {
			labels++
		}
		return true
	})
	if labels != 2 {
		t.Errorf("inner lists show y %d times, want 2", labels)
	}
	data["l"] = list
	data["inner"] = []any{}
	set()
	other := testing.AllocsPerRun(5, func() { tr.SetData("e", "s", "var", obj{"a": 1.0}) })
	if other > 20000 { // 71000 when every update copied the list; the rest is its bindings
		t.Errorf("%v allocations for an update no list reads", other)
	}
	data["l"] = list[:1]
	set()
	if text("o.0.1") != "a 2" || text("o.1.1") != nil {
		t.Errorf("the list did not shrink")
	}
}

// A list from an entry keeps its value where the expression also reads live data.
func TestEachListInLiveExpression(t *testing.T) {
	n, err := Compile(obj{"widget": "each", "id": "o", "props": obj{"in": "gmcp.l"}, "children": []any{
		obj{"widget": "label", "props": obj{"text": "{len(coalesce(gmcp.none, item.tags))}"}}}})
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTrees(Options{})
	id, _ := tr.Mount("u", "s", Surface{Kind: "panel"}, n)
	tr.SetData("e", "s", "gmcp", obj{"l": []any{obj{"tags": []any{"a", "b\"\\\n"}}}})
	ts, _ := tr.Tree(id)
	if got := ts.Root.Children[0].Props["text"]; Format(got) != "2" {
		t.Errorf("len of the entry's list: %v (%v)", got, ts.Root.Children[0].Bind)
	}
}

// Every value an entry has held makes an expression of its own: the cache of them is bounded.
func TestExprCacheBounded(t *testing.T) {
	n, err := Compile(obj{"widget": "each", "props": obj{"in": "gmcp.l"}, "children": []any{
		obj{"widget": "label", "props": obj{"text": "{item + gmcp.hp}"}}}})
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTrees(Options{})
	tr.Mount("u", "s", Surface{Kind: "panel"}, n)
	for i := range 3 * maxCachedExprs {
		tr.SetData("e", "s", "gmcp", obj{"l": []any{float64(i)}, "hp": 1.0})
	}
	if len(tr.exprs) > maxCachedExprs {
		t.Errorf("%d expressions kept", len(tr.exprs))
	}
}

func TestEachBodyIsValidated(t *testing.T) {
	_, err := NewTrees(Options{}).Mount("u", "s", Surface{Kind: "panel"}, &Node{ID: "r", Widget: "col",
		Each: &Each{In: "gmcp.l", Body: []*Node{{ID: "b", Widget: "label", Props: map[string]Value{"tone": "no such tone"}}}}})
	if err == nil {
		t.Error("a body the catalogue refuses was mounted")
	}
}

// A list cut short says so, once.
func TestEachCutShortIsReported(t *testing.T) {
	n, err := Compile(obj{"widget": "each", "props": obj{"in": "gmcp.l"}, "children": []any{obj{"widget": "label", "props": obj{"text": "x"}}}})
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	tr := NewTrees(Options{Warn: func(_ string, _ Owner, msg string) { said = append(said, msg) }})
	tr.Mount("u", "s", Surface{Kind: "panel"}, n)
	list := make([]any, maxEachItems+1)
	for i := range list {
		list[i] = float64(i)
	}
	for range 3 {
		tr.SetData("e", "s", "gmcp", obj{"l": list})
		list = append(list, 0.0)
	}
	if len(said) != 1 {
		t.Errorf("said %q", said)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const vitalsXML = `<ui>
  <component name="Vital" props="name,value,max,tone=ok">
    <bar label="{name}" value="{value}" max="{max}" tone="{tone}" text="{value}/{max}"/>
  </component>
  <vbox gap="4px">
    <heading>Vitals</heading>
    <Vital name="HP" value="{gmcp.Char.Vitals.hp}" max="{gmcp.Char.Vitals.maxhp}"/>
    <Vital name="MP" value="{@Char.Vitals:mp}" max="{@Char.Vitals:maxmp}" tone="accent" grow="1"/>
    <if test="{gmcp.Char.Vitals.hp &lt; 20}"><label text="Low health" tone="alert"/></if>
    <else><label text="Fine {gmcp.Char.Vitals.hp}"/></else>
    <each in="{gmcp.Char.Items}" as="it" dir="row" wrap="true" gap="1c">
      <button text="{it.name} x{it.n}" on-click="drink {it.name}"/>
    </each>
  </vbox>
</ui>`

// follower checks that applying every update to a copy gives the model's tree.
type follower struct {
	snap Snapshot
	ups  []Update
	t    *testing.T
}

func (f *follower) on(u Update) {
	f.ups = append(f.ups, u)
	b, err := json.Marshal(u)
	if err != nil {
		f.t.Fatal(err)
	}
	var wire Update
	if err := json.Unmarshal(b, &wire); err != nil {
		f.t.Fatal(err)
	}
	if f.snap, err = f.snap.Apply(wire); err != nil {
		f.t.Fatalf("follower: %v (%s)", err, b)
	}
}

func (f *follower) check(trees *Trees) {
	f.t.Helper()
	a, _ := json.Marshal(trees.Snapshot("").Trees[0].Root)
	b, _ := json.Marshal(f.snap.Trees[0].Root)
	if string(a) != string(b) {
		f.t.Fatalf("follower differs\n model %s\n copy  %s", a, b)
	}
}

func gmcpData(hp float64, items ...Value) Value {
	return map[string]Value{"Char": map[string]Value{"Vitals": map[string]Value{"hp": hp, "maxhp": "100", "mp": "30", "maxmp": 50.0}, "Items": items}}
}

func thing(id, name string, n float64) Value {
	return map[string]Value{"id": id, "name": name, "n": n}
}

func find1(root *Node, pred func(*Node) bool) (out []*Node) {
	walk(root, nil, func(n, _ *Node) bool {
		if pred(n) {
			out = append(out, n)
		}
		return true
	})
	return out
}

func texts(root *Node, widget string) (out []string) {
	for _, n := range find1(root, func(n *Node) bool { return n.Widget == widget && !CondHidden(n) }) {
		out = append(out, Format(n.Props["text"]))
	}
	return out
}

func TestCompileXML(t *testing.T) {
	root, err := Compile(vitalsXML)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(root)
	for _, want := range []string{`"value":"@gmcp.Char.Vitals.hp"`, `"each":{"in":"gmcp.Char.Items"`, `"show_if":"=!(!((gmcp.Char.Vitals.hp \u003c 20)))"`, `"grow":1`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("compiled tree lacks %s\n%s", want, js)
		}
	}
	// the compiled tree survives the wire, as it does from a script
	var again Node
	if err := json.Unmarshal(js, &again); err != nil {
		t.Fatal(err)
	}
	trees := NewTrees(Options{})
	f := &follower{t: t}
	trees.Subscribe(f.on)
	if _, err := trees.Mount("pkg:x", "w", Surface{Kind: "dock"}, &again); err != nil {
		t.Fatal(err)
	}
	set := func(v Value) []Patch {
		t.Helper()
		before := len(f.ups)
		if err := trees.SetData("engine", "w", "gmcp", v); err != nil {
			t.Fatal(err)
		}
		f.check(trees)
		var ps []Patch
		for _, u := range f.ups[before:] {
			ps = append(ps, u.Patches...)
		}
		return ps
	}
	set(gmcpData(80, thing("a", "ale", 2), thing("b", "bread", 1)))
	now := func() *Node { return trees.Snapshot("").Trees[0].Root }
	gauges := find1(now(), func(n *Node) bool { return n.Widget == "gauge" })
	if len(gauges) != 2 || gauges[0].Props["value"] != 80.0 || gauges[0].Props["max"] != 100.0 || gauges[0].Props["text"] != "80/100" {
		t.Fatalf("gauges: %+v", gauges[0].Props)
	}
	if gauges[1].Props["value"] != 30.0 || gauges[1].Props["text"] != "30/50" || gauges[1].Layout.Grow != 1 {
		t.Fatalf("second gauge: %+v %+v", gauges[1].Props, gauges[1].Layout)
	}
	if got := strings.Join(texts(now(), "label"), "|"); got != "Fine 80" {
		t.Fatalf("labels %q", got)
	}
	if got := strings.Join(texts(now(), "button"), "|"); got != "ale x2|bread x1" {
		t.Fatalf("buttons %q", got)
	}
	if b := find1(now(), func(n *Node) bool { return n.Widget == "button" }); b[0].On["click"].Command != "drink ale" {
		t.Fatalf("command %+v", b[0].On)
	}

	// one value changes: only set_prop patches
	for _, p := range set(gmcpData(10, thing("a", "ale", 2), thing("b", "bread", 1))) {
		if p.Op != OpSetProp {
			t.Errorf("vitals change sent %s", p.Op)
		}
	}
	if got := strings.Join(texts(now(), "label"), "|"); got != "Low health" {
		t.Fatalf("labels %q", got)
	}
	ops := func(ps []Patch) (out []string) {
		for _, p := range ps {
			out = append(out, string(p.Op))
		}
		return out
	}
	if got := ops(set(gmcpData(10, thing("a", "ale", 1), thing("b", "bread", 1)))); strings.Join(got, ",") != "set_prop" {
		t.Errorf("item change sent %v", got)
	}
	if got := ops(set(gmcpData(10, thing("a", "ale", 1), thing("c", "cheese", 3)))); strings.Join(got, ",") != "remove,insert" {
		t.Errorf("item swap sent %v", got)
	}
	if got := ops(set(gmcpData(10, thing("c", "cheese", 3), thing("a", "ale", 1)))); strings.Join(got, ",") != "replace" {
		t.Errorf("reorder sent %v", got)
	}
	if got := ops(set(gmcpData(10))); len(got) != 2 {
		t.Errorf("emptied list sent %v", got)
	}
	// a later script patch still passes validation
	if err := trees.Apply("t1", []Patch{{Op: OpSetProp, Node: now().ID, Prop: "tip", Value: "x"}}); err != nil {
		t.Fatal(err)
	}
}

func TestCompileObjectSlots(t *testing.T) {
	src := map[string]any{
		"components": map[string]any{"Card": map[string]any{"props": map[string]any{"title": "?"}, "view": map[string]any{
			"widget": "box", "props": map[string]any{"title": "{title}"}, "children": []any{
				map[string]any{"widget": "slot", "children": []any{map[string]any{"widget": "label", "props": map[string]any{"text": "empty"}}}},
				map[string]any{"widget": "slot", "props": map[string]any{"name": "foot"}}}}}},
		"view": map[string]any{"widget": "col", "children": []any{
			map[string]any{"widget": "Card", "props": map[string]any{"title": "A {gmcp.Room.Info.name}"}, "children": []any{
				map[string]any{"widget": "label", "props": map[string]any{"text": "in {gmcp.Room.Info.area}", "slot": "foot"}},
				map[string]any{"widget": "label", "props": map[string]any{"text": "body"}}}},
			map[string]any{"widget": "Card", "layout": map[string]any{"h": "3c"}}}}}
	root, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(texts(root, "label"), "|"); got != "body||empty" {
		t.Fatalf("labels %q", got)
	}
	if root.Children[0].Bind["title"] != `=("A " + str(gmcp.Room.Info.name))` {
		t.Fatalf("title bind %q", root.Children[0].Bind["title"])
	}
	if root.Children[1].Props["title"] != "?" || root.Children[1].Layout.H != "3c" {
		t.Fatalf("second card %+v %+v", root.Children[1].Props, root.Children[1].Layout)
	}
}

func TestCompileErrors(t *testing.T) {
	for _, src := range []string{
		`<label text="{nothing}"/>`, `<nope/>`, `<label colour="#fff"/>`, `<label text="{1 +"/>`, `<else/>`,
		`<ui><component name="A"><A/></component><A/></ui>`, `<col w="{gmcp.a.b}"/>`, `<!DOCTYPE x><col/>`,
	} {
		if _, err := Compile(src); err == nil {
			t.Errorf("%s compiled", src)
		}
	}
	root, err := Compile(`<label text="a {{b}} {@Char.Vitals:hp|default:-} {1+1}"/>`)
	if err != nil {
		t.Fatal(err)
	}
	if got := root.Bind["text"]; got != `=((("a {b} " + str(coalesce(gmcp.Char.Vitals.hp, "-"))) + " ") + "2")` {
		t.Fatalf("bind %s", got)
	}
}

// testdata/jsx-sample.json is what cairn-js's JSX factory makes of tests/jsx_sample.tsx.
func TestCompileJSXOutput(t *testing.T) {
	b, err := os.ReadFile("testdata/jsx-sample.json")
	if err != nil {
		t.Fatal(err)
	}
	var src any
	if err := json.Unmarshal(b, &src); err != nil {
		t.Fatal(err)
	}
	root, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	trees := NewTrees(Options{})
	if _, err := trees.Mount("pkg:x", "w", Surface{Kind: "dock"}, root); err != nil {
		t.Fatal(err)
	}
	if err := trees.SetData("engine", "w", "gmcp", gmcpData(5, thing("a", "ale", 1))); err != nil {
		t.Fatal(err)
	}
	now := trees.Snapshot("").Trees[0].Root
	if g := find1(now, func(n *Node) bool { return n.Widget == "gauge" }); len(g) != 2 || g[0].Props["value"] != 5.0 || g[1].Props["tone"] != "accent" {
		t.Fatalf("gauges %+v", g)
	}
	if got := strings.Join(texts(now, "label"), "|") + "/" + strings.Join(texts(now, "button"), "|"); got != "Low health/ale" {
		t.Fatalf("texts %q", got)
	}
}

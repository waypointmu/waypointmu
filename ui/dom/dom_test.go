// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"reflect"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

const page = `<style>
:root { --hp: #c0392b }
body { color: #ddd }
.panel { border: 1px solid #555; border-radius: 4px; padding: 8px; display: flex; flex-direction: column; gap: 6px }
.bar { height: 10px; background: #222 }
.bar > i { display: block; width: 25%; height: 100%; background: var(--hp) }
.hide { display: none }
.title:hover { color: white }
#log { overflow-y: auto; height: 100px }
.row { display: flex; justify-content: space-between }
</style>
<div class="panel" id="p">
  <h3 class="title">Ship <b>Status</b></h3>
  <div class="bar" id="hp"><i></i></div>
  <div class="row"><button id="go" data-cmd="launch">Launch</button><span class="hide">no</span></div>
  <ul id="log"><li>one</li><li>two</li></ul>
  <form id="f"><input id="name" value="x" placeholder="name"><label for="c">Shields</label><input type="checkbox" id="c" checked>
  <select id="s"><option value="a">A</option><option value="b" selected>B</option></select></form>
</div>`

func find(n *ui.Node, id ui.NodeID) *ui.Node {
	if n.ID == id {
		return n
	}
	for _, k := range n.Children {
		if f := find(k, id); f != nil {
			return f
		}
	}
	return nil
}

func mustCall(t *testing.T, d *Doc, id int, op string, args ...any) Result {
	t.Helper()
	r, err := d.Call(id, op, args)
	if err != nil {
		t.Fatalf("%s: %v", op, err)
	}
	return r
}

func byID(t *testing.T, d *Doc, id string) int {
	t.Helper()
	r := mustCall(t, d, 0, "getElementById", id)
	if r.N == nil {
		t.Fatalf("no element %s", id)
	}
	return *r.N
}

func TestCompile(t *testing.T) {
	d, err := New(1, page, Options{})
	if err != nil {
		t.Fatal(err)
	}
	go_ := byID(t, d, "go")
	mustCall(t, d, go_, "listen", "click", true)
	root, err := d.Compile("cb")
	if err != nil {
		t.Fatal(err)
	}
	p := find(root, "p")
	if p == nil || p.Widget != "box" || p.Props["border"] != "rounded" || p.Layout.Dir != "col" || p.Layout.Gap != "6px" {
		t.Fatalf("panel %+v", p)
	}
	hp := find(root, "hp")
	if hp == nil || hp.Widget != "gauge" || hp.Props["value"] != 25.0 || hp.Props["fill"] != "#c0392b" {
		t.Fatalf("bar %+v", hp)
	}
	b := find(root, "go")
	if b == nil || b.Widget != "button" || b.Props["text"] != "Launch" || b.On["click"].Callback != "cb" || b.On["click"].Args["node"] != float64(go_) {
		t.Fatalf("button %+v", b)
	}
	if c := find(root, "c"); c == nil || c.Widget != "toggle" || c.Props["value"] != true || c.Props["text"] != "Shields" {
		t.Fatalf("check %+v", c)
	}
	if s := find(root, "s"); s == nil || s.Widget != "select" || s.Props["value"] != "b" {
		t.Fatalf("select %+v", s)
	}
	if s := find(root, "log.s"); s == nil || s.Widget != "scroll" {
		t.Fatalf("scroll %+v", s)
	}
	title := p.Children[0]
	if title.Widget != "label" || title.Props["text"] != "Ship Status" || title.Props["style"] == nil {
		t.Fatalf("title %+v", title)
	}
	if strings.Contains(flat(root), "|no") {
		t.Fatalf("a hidden element is shown: %s", flat(root))
	}
	if !strings.Contains(flat(root), "• one") {
		t.Fatalf("list items: %s", flat(root))
	}
}

func flat(n *ui.Node) string {
	s := ""
	if v, ok := n.Props["text"].(string); ok {
		s = "|" + v
	}
	for _, k := range n.Children {
		s += flat(k)
	}
	return s
}

// Changes turns the old tree into the new one, through the patch operations a mounted tree takes.
func TestChanges(t *testing.T) {
	d, err := New(1, page, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Changes(); err == nil {
		t.Fatal("changes before compile")
	}
	root, err := d.Compile("")
	if err != nil {
		t.Fatal(err)
	}
	store := ui.NewTrees(ui.Options{})
	id, err := store.Mount("user", "w", ui.Surface{Kind: "panel"}, root)
	if err != nil {
		t.Fatal(err)
	}
	check := func(what string) []ui.Patch {
		t.Helper()
		ps, err := d.Changes()
		if err != nil {
			t.Fatal(what, err)
		}
		if len(ps) > 0 {
			if err := store.Apply(id, ps); err != nil {
				t.Fatal(what, err, ps)
			}
		}
		want, err := d.build()
		if err != nil {
			t.Fatal(what, err)
		}
		tr := store.Snapshot("w").Trees[0]
		if !reflect.DeepEqual(norm(tr.Root), norm(want)) {
			t.Fatalf("%s: mounted %s, want %s (%v)", what, flat(tr.Root), flat(want), ps)
		}
		return ps
	}
	if ps := check("nothing"); len(ps) != 0 {
		t.Fatal(ps)
	}
	log := byID(t, d, "log")
	li := *mustCall(t, d, 0, "createElement", "li").N
	mustCall(t, d, li, "set", "textContent", "three")
	mustCall(t, d, log, "appendChild", map[string]any{"$n": float64(li)})
	if ps := check("append"); len(ps) != 1 || ps[0].Op != ui.OpInsert {
		t.Fatal(ps)
	}
	kids := *mustCall(t, d, log, "get", "children").L
	mustCall(t, d, log, "insertBefore", map[string]any{"$n": float64(kids[2])}, map[string]any{"$n": float64(kids[0])})
	check("move within")
	mustCall(t, d, byID(t, d, "p"), "appendChild", map[string]any{"$n": float64(kids[1])})
	check("move between")
	mustCall(t, d, byID(t, d, "p"), "set", "innerHTML", `<p id="x">gone</p><p>y</p>`)
	check("replace all")
	mustCall(t, d, byID(t, d, "x"), "styleSet", "color", "red")
	if ps := check("style"); len(ps) != 1 || ps[0].Op != ui.OpSetProp || ps[0].Prop != "style" {
		t.Fatal(ps)
	}
	mustCall(t, d, byID(t, d, "x"), "classAdd", "hide")
	if ps := check("hide"); len(ps) != 1 || ps[0].Op != ui.OpRemove {
		t.Fatal(ps)
	}
}

func norm(n *ui.Node) *ui.Node {
	c := n.Clone()
	var walk func(x *ui.Node)
	walk = func(x *ui.Node) {
		if len(x.Props) == 0 {
			x.Props = nil
		}
		if len(x.Children) == 0 {
			x.Children = nil
		}
		for _, k := range x.Children {
			walk(k)
		}
	}
	walk(c)
	return c
}

func TestSelectorsAndAttributes(t *testing.T) {
	d, err := New(1, `<div id="a" class="x y" data-ship-name="Y"><p>1</p><p class="z">2</p></div>`, Options{})
	if err != nil {
		t.Fatal(err)
	}
	a := byID(t, d, "a")
	for sel, n := range map[string]int{"p": 2, "div > p:first-child": 1, ".x.y p.z": 1, "p + p": 1, "[data-ship-name=Y] p:nth-child(2)": 1, "p:not(.z)": 1, "span": 0} {
		if got := len(*mustCall(t, d, 0, "querySelectorAll", sel).L); got != n {
			t.Errorf("%s: %d, want %d", sel, got, n)
		}
	}
	if v := mustCall(t, d, a, "dataGet", "shipName").V; v != "Y" {
		t.Error("dataset", v)
	}
	mustCall(t, d, a, "classToggle", "x")
	if v := mustCall(t, d, a, "get", "className").V; v != "y" {
		t.Error("classes", v)
	}
	mustCall(t, d, a, "set", "innerHTML", "<b>&lt;i&gt;</b>")
	if v := mustCall(t, d, a, "get", "innerHTML").V; v != "<b>&lt;i&gt;</b>" {
		t.Error("innerHTML", v)
	}
	if v := mustCall(t, d, a, "get", "textContent").V; v != "<i>" {
		t.Error("textContent", v)
	}
}

func TestLimits(t *testing.T) {
	if _, err := New(1, strings.Repeat("x", MaxMarkup+1), Options{}); err == nil {
		t.Error("markup")
	}
	if _, err := New(1, strings.Repeat("<div>", MaxDepth+2), Options{}); err == nil {
		t.Error("depth")
	}
	d, err := New(1, "<div id=a></div>", Options{})
	if err != nil {
		t.Fatal(err)
	}
	a := byID(t, d, "a")
	// redrawing forever stays within the node limit: the replaced nodes are dropped
	for i := range 3 * MaxNodes / 100 {
		mustCall(t, d, a, "set", "innerHTML", strings.Repeat("<p>x</p>", 50)+ui.Format(float64(i)))
	}
	// what is attached counts
	var last error
	for i := 0; i < MaxNodes && last == nil; i++ {
		_, last = d.Call(a, "append", []any{"x"})
	}
	if last == nil {
		t.Error("no node limit")
	}
	d, _ = New(1, strings.Repeat("<div>a</div>", MaxComponents), Options{})
	if _, err := d.Compile(""); err == nil {
		t.Error("component limit")
	}
}

func TestUnsupportedIsSaid(t *testing.T) {
	d, err := New(1, `<style>@media screen { p { color: red } } p { position: absolute; animation: a 1s } p::before { content: "x" }</style><p onclick="x()">a</p><script>1</script>`, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Compile(""); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(d.Unsupported(), "\n")
	for _, want := range []string{"media", "position", "animation", "before", "onclick", "script"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s is not said: %s", want, got)
		}
	}
}

// Whatever a script asks, the answer is a result or an error: a panic would take the client down.
func TestHostileCalls(t *testing.T) {
	ops := []string{"get", "set", "getAttribute", "setAttribute", "toggleAttribute", "appendChild", "insertBefore", "removeChild", "replaceChild",
		"remove", "append", "prepend", "replaceChildren", "before", "after", "replaceWith", "insertAdjacentHTML", "insertAdjacentElement",
		"insertAdjacentText", "cloneNode", "classToggle", "classReplace", "styleSet", "computed", "dataSet", "scrollIntoView", "path", "input",
		"form", "matches", "closest", "contains", "querySelector", "listen", "createElement", "createTextNode", "getElementById", "compile", "changes"}
	d, err := New(1, `<div id="a"><p id="b">x</p><input id="c" type="radio"></div>`, Options{})
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := byID(t, d, "a"), byID(t, d, "b"), byID(t, d, "c")
	frag := *mustCall(t, d, 0, "createDocumentFragment").N
	text := *mustCall(t, d, 0, "createTextNode", "t").N
	ids := []int{0, d.body.id, a, b, c, frag, text, 9999, -1}
	ref := func(i int) any { return map[string]any{"$n": float64(i)} }
	args := [][]any{nil, {""}, {"a["}, {"textContent", "v"}, {"innerHTML", "<b>"}, {"beforebegin", "<i>"}, {"afterend", ref(a)},
		{ref(a)}, {ref(d.body.id)}, {ref(b), ref(a)}, {ref(frag), ref(frag)}, {ref(text), nil}, {true}, {"x", "y", "z"}, {map[string]any{"$n": "q"}}}
	d.Compile("cb")
	for range 3 {
		for _, id := range ids {
			for _, op := range ops {
				for _, ar := range args {
					d.Call(id, op, ar)
				}
			}
		}
		d.Changes()
	}
	if d.body.parent != nil || d.nodes[d.body.id] != d.body {
		t.Fatal("the body was moved or dropped")
	}
}

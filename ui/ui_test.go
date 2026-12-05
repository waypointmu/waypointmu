// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestParseLength(t *testing.T) {
	cases := []struct {
		in      string
		cells   float64 // in a 100-cell parent, 8 px cells, horizontal
		fr      float64
		auto    bool
		fromEnd bool
		bad     bool
	}{
		{in: "12c", cells: 12},
		{in: "120px", cells: 15},
		{in: "30%", cells: 30},
		{in: "2fr", fr: 2},
		{in: "auto", auto: true},
		{in: "100%-20px", cells: 97.5},
		{in: "50%+2c", cells: 52},
		{in: "-10c", cells: -10, fromEnd: true},
		{in: "16", cells: 2}, // CMCP abstract units: 8 per cell wide
		{in: "12q", bad: true},
		{in: "%", bad: true},
		{in: "0fr", bad: true},
	}
	for _, c := range cases {
		l, err := ParseLength(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("%q: want an error", c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got := l.cells(100, 8, 8); !near(got, c.cells) || l.Fr != c.fr || l.Auto != c.auto || l.FromEnd != c.fromEnd {
			t.Errorf("%q: cells %v fr %v auto %v fromEnd %v", c.in, got, l.Fr, l.Auto, l.FromEnd)
		}
	}
}

func n(id, widget string, l Layout, kids ...*Node) *Node {
	return &Node{ID: NodeID(id), Widget: widget, Layout: l, Children: kids}
}

func TestSolve(t *testing.T) {
	type want struct {
		id         string
		x, y, w, h float64
	}
	cases := []struct {
		name  string
		root  *Node
		w, h  float64
		front string
		want  []want
		check func(t *testing.T, r LayoutResult)
	}{
		{name: "row: fixed cells then fr share the rest",
			root: n("r", "row", Layout{Dir: "row"}, n("a", "box", Layout{W: "10c"}), n("b", "box", Layout{W: "1fr"}), n("c", "box", Layout{W: "3fr"})),
			w:    50, h: 10,
			want: []want{{"a", 0, 0, 10, 10}, {"b", 10, 0, 10, 10}, {"c", 20, 0, 30, 10}}},
		{name: "col: percent of the whole parent, px by cell height",
			root: n("r", "col", Layout{Dir: "col"}, n("a", "box", Layout{H: "25%"}), n("b", "box", Layout{H: "32px"}), n("c", "box", Layout{})),
			w:    40, h: 20,
			want: []want{{"a", 0, 0, 40, 5}, {"b", 0, 5, 40, 2}, {"c", 0, 7, 40, 13}}},
		{name: "expression 100%-20px with 8 px cells",
			root: n("r", "row", Layout{Dir: "row"}, n("a", "box", Layout{W: "100%-20px"})),
			w:    100, h: 4,
			want: []want{{"a", 0, 0, 97.5, 4}}},
		{name: "abs: from the far edge, percent and cells",
			root: n("r", "box", Layout{Dir: "abs"}, n("a", "label", Layout{X: "-10c", Y: "50%", W: "8c", H: "2c"})),
			w:    80, h: 20,
			want: []want{{"a", 70, 10, 8, 2}}},
		{name: "gap and pad",
			root: n("r", "row", Layout{Dir: "row", Gap: "2c", Pad: "1c"}, n("a", "box", Layout{}), n("b", "box", Layout{})),
			w:    22, h: 6,
			want: []want{{"a", 1, 1, 9, 4}, {"b", 12, 1, 9, 4}}},
		{name: "minimums that do not fit in a row reflow into a column",
			root: n("r", "row", Layout{Dir: "row"}, n("a", "box", Layout{MinW: "30c"}), n("b", "box", Layout{MinW: "30c"})),
			w:    40, h: 10,
			check: func(t *testing.T, r LayoutResult) {
				if !r["r"].Reflowed {
					t.Fatal("row was not reflowed")
				}
				if a, b := r["a"], r["b"]; a.Y != 0 || b.Y != 5 || a.W != 40 {
					t.Fatalf("reflowed boxes a=%+v b=%+v", a, b)
				}
			}},
		{name: "column overflow when minimums exceed the height",
			root: n("r", "col", Layout{Dir: "col"}, n("a", "box", Layout{MinH: "8c"}), n("b", "box", Layout{MinH: "8c"})),
			w:    10, h: 10,
			check: func(t *testing.T, r LayoutResult) {
				if !r["r"].Overflow || r["b"].H != 8 {
					t.Fatalf("overflow %v, b %+v", r["r"].Overflow, r["b"])
				}
			}},
		{name: "fixed shrinks to its minimum before overflowing, collapsible hides first",
			root: n("r", "row", Layout{Dir: "row"}, n("a", "box", Layout{W: "30c", MinW: "10c"}), n("x", "box", Layout{W: "20c", Collapse: true}), n("b", "box", Layout{W: "1fr"})),
			w:    20, h: 3,
			check: func(t *testing.T, r LayoutResult) {
				if _, shown := r["x"]; shown {
					t.Fatal("collapsible node still shown")
				}
				if a := r["a"]; !near(a.W, 20) {
					t.Fatalf("a %+v", a)
				}
			}},
		{name: "max caps a fr child",
			root: n("r", "row", Layout{Dir: "row"}, n("a", "box", Layout{MaxW: "5c"}), n("b", "box", Layout{W: "10c"})),
			w:    30, h: 2,
			want: []want{{"a", 0, 0, 5, 2}, {"b", 5, 0, 10, 2}}},
		{name: "only and per-front-end overrides",
			root: n("r", "row", Layout{Dir: "row"}, n("g", "box", Layout{Only: []string{"gui"}}), n("a", "box", Layout{W: "10c", TUI: &Layout{W: "4c"}})),
			w:    20, h: 2, front: "tui",
			check: func(t *testing.T, r LayoutResult) {
				if _, shown := r["g"]; shown {
					t.Fatal("gui-only node shown in tui")
				}
				if r["a"].W != 4 {
					t.Fatalf("tui override not applied: %+v", r["a"])
				}
			}},
		{name: "grid",
			root: n("r", "grid", Layout{Dir: "grid", Cols: 2}, n("a", "box", Layout{}), n("b", "box", Layout{}), n("c", "box", Layout{})),
			w:    10, h: 4,
			want: []want{{"a", 0, 0, 5, 2}, {"b", 5, 0, 5, 2}, {"c", 0, 2, 5, 2}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Solve(c.root, c.w, c.h, Nominal, c.front)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				b, ok := r[NodeID(w.id)]
				if !ok || !near(b.X, w.x) || !near(b.Y, w.y) || !near(b.W, w.w) || !near(b.H, w.h) {
					t.Errorf("%s: got %+v want x%v y%v w%v h%v", w.id, b, w.x, w.y, w.w, w.h)
				}
			}
			if c.check != nil {
				c.check(t, r)
			}
		})
	}
}

// Rounded edges tile: siblings share edges, with no gap and no overlap.
func TestSolveEdgesTile(t *testing.T) {
	root := n("r", "row", Layout{Dir: "row"}, n("a", "box", Layout{}), n("b", "box", Layout{}), n("c", "box", Layout{}))
	r, err := Solve(root, 10, 1, Nominal, "tui")
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := r["a"], r["b"], r["c"]
	if a.Col != 0 || a.Col+a.Cols != b.Col || b.Col+b.Cols != c.Col || c.Col+c.Cols != 10 {
		t.Fatalf("edges do not tile: %+v %+v %+v", a, b, c)
	}
	if !near(a.PW, a.W*8) || !near(a.PH, 16) {
		t.Fatalf("pixels: %+v", a)
	}
}

type sink struct{ events []Event }

func (s *sink) Callback(_ Owner, e Event) { s.events = append(s.events, e) }

type runner struct{ cmds []string }

func (r *runner) RunCommand(_ string, _ Owner, c string, _ map[string]Value) {
	r.cmds = append(r.cmds, c)
}

func vitals() *Node {
	return &Node{ID: "root", Widget: "col", Layout: Layout{Dir: "col"}, Children: []*Node{
		{ID: "hp", Widget: "gauge", Props: map[string]Value{"max": 100}, Bind: map[string]string{"value": "@gmcp.Char.Vitals.hp"}},
		{ID: "heal", Widget: "button", Props: map[string]Value{"text": "Heal"}, On: map[string]Action{"click": {Command: "cast heal"}}},
		{ID: "note", Widget: "label", Props: map[string]Value{"text": "ok"}, On: map[string]Action{"click": {Callback: "cb1"}}},
	}}
}

// Following the update stream from an empty snapshot gives the model's snapshot.
func TestPatchReplay(t *testing.T) {
	tr := NewTrees(Options{})
	var updates []Update
	tr.Subscribe(func(u Update) { updates = append(updates, u) })
	tree, err := tr.Mount("pkg:a", "s1", Surface{Kind: "panel", Dock: "right"}, vitals())
	if err != nil {
		t.Fatal(err)
	}
	steps := []func() error{
		func() error {
			return tr.SetData("engine", "s1", "gmcp", map[string]Value{"Char": map[string]Value{"Vitals": map[string]Value{"hp": 45}}})
		},
		func() error {
			return tr.Apply(tree, []Patch{{Op: OpSetProp, Node: "note", Prop: "text", Value: "hit"}, {Op: OpInsert, Node: "root", Index: 0, Sub: &Node{ID: "t", Widget: "text", Props: map[string]Value{"value": "x"}}}})
		},
		func() error { return tr.Apply(tree, []Patch{{Op: OpSetLayout, Node: "hp", Layout: &Layout{H: "1c"}}}) },
		func() error {
			return tr.Apply(tree, []Patch{{Op: OpReplace, Node: "t", Sub: &Node{ID: "t2", Widget: "heading", Props: map[string]Value{"value": "H"}}}})
		},
		func() error { return tr.Bind(tree, "note", "text", "@gmcp.Char.Vitals.hp") },
		func() error { return tr.Apply(tree, []Patch{{Op: OpRemove, Node: "heal"}}) },
		func() error {
			return tr.SetData("engine", "s1", "gmcp", map[string]Value{"Char": map[string]Value{"Vitals": map[string]Value{"hp": 12}}})
		},
	}
	for i, f := range steps {
		if err := f(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	other, _ := tr.Mount("pkg:b", "s1", Surface{Kind: "screen"}, &Node{ID: "x", Widget: "textport"})
	if err := tr.Unmount(other); err != nil {
		t.Fatal(err)
	}
	var s Snapshot
	for _, u := range updates {
		// Every update survives JSON, as it would on the wire to a remote head.
		b, err := json.Marshal(u)
		if err != nil {
			t.Fatal(err)
		}
		var w Update
		if err := json.Unmarshal(b, &w); err != nil {
			t.Fatal(err)
		}
		if s, err = s.Apply(w); err != nil {
			t.Fatalf("replay seq %d of %s: %v", u.Seq, u.Tree, err)
		}
	}
	want := tr.Snapshot("")
	if !reflect.DeepEqual(jsonOf(t, s), jsonOf(t, want)) {
		t.Fatalf("replayed snapshot differs:\n got %s\nwant %s", jsonOf(t, s), jsonOf(t, want))
	}
	// A missed update is detected.
	if _, err := s.Apply(Update{Tree: tree, Seq: want.Trees[0].Seq + 2}); !errors.Is(err, ErrSeq) {
		t.Fatalf("out-of-sequence update: %v", err)
	}
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSnapshotJSONRoundTrip(t *testing.T) {
	tr := NewTrees(Options{})
	if _, err := tr.Mount("user", "s", Surface{Kind: "screen"}, vitals()); err != nil {
		t.Fatal(err)
	}
	s := tr.Snapshot("s")
	b := jsonOf(t, s)
	var back Snapshot
	if err := json.Unmarshal([]byte(b), &back); err != nil {
		t.Fatal(err)
	}
	if jsonOf(t, back) != b {
		t.Fatalf("round trip changed the snapshot:\n%s\n%s", b, jsonOf(t, back))
	}
	// The snapshot is a copy: mutating it does not touch the model.
	s.Trees[0].Root.Props = map[string]Value{"x": 1.0}
	if tr.Snapshot("s").Trees[0].Root.Props != nil {
		t.Fatal("snapshot shares memory with the model")
	}
}

func TestBindings(t *testing.T) {
	tr := NewTrees(Options{})
	var updates []Update
	tr.Subscribe(func(u Update) { updates = append(updates, u) })
	tree, err := tr.Mount("pkg:a", "s1", Surface{Kind: "panel"}, &Node{ID: "g", Widget: "gauge",
		Bind: map[string]string{"value": "@cmcp.Space.Damage.Stat:hull.cur", "max": "@cmcp.Space.Damage.Stat:hull.max"}})
	if err != nil {
		t.Fatal(err)
	}
	hull := func(cur, mx float64) Value {
		return map[string]Value{"Space.Damage.Stat": map[string]Value{"hull": map[string]Value{"cur": cur, "max": mx}}}
	}
	if err := tr.SetData("ext:cmcp-0.2", "s1", "cmcp", hull(40, 100)); err != nil {
		t.Fatal(err)
	}
	g := tr.Snapshot("s1").Trees[0].Root
	if g.Props["value"] != 40.0 || g.Props["max"] != 100.0 {
		t.Fatalf("bound props %v", g.Props)
	}
	n0 := len(updates)
	if err := tr.SetData("ext:cmcp-0.2", "s1", "cmcp", hull(40, 100)); err != nil {
		t.Fatal(err)
	}
	if len(updates) != n0 {
		t.Fatal("unchanged data produced an update")
	}
	if err := tr.SetData("ext:cmcp-0.2", "s1", "cmcp", hull(35, 100)); err != nil {
		t.Fatal(err)
	}
	last := updates[len(updates)-1]
	if len(last.Patches) != 1 || last.Patches[0].Prop != "value" || last.Patches[0].Value != 35.0 {
		t.Fatalf("want one set_prop of value=35, got %+v", last.Patches)
	}
	if err := tr.SetData("pkg:evil", "s1", "cmcp", hull(1, 1)); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("another owner wrote the root: %v", err)
	}
	// Data for another session leaves this tree alone; missing data removes the prop.
	if err := tr.SetData("ext:cmcp-0.2", "s2", "cmcp", hull(1, 1)); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetData("ext:cmcp-0.2", "s1", "cmcp", map[string]Value{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := tr.Snapshot("s1").Trees[0].Root.Props["value"]; ok {
		t.Fatal("prop kept after its data went away")
	}
	if err := tr.Bind(tree, "g", "value", "no-at"); err == nil {
		t.Fatal("bad path accepted")
	}
}

func TestValidationAndAtomicApply(t *testing.T) {
	tr := NewTrees(Options{})
	bad := []*Node{
		{ID: "a", Widget: "nope"},
		{ID: "a", Widget: "gauge"}, // value required (set or bound)
		{ID: "a", Widget: "button", Props: map[string]Value{"text": "x", "enabled": "yes"}},
		{ID: "a", Widget: "box", Props: map[string]Value{"border": "wavy"}},
		{ID: "a", Widget: "label", Props: map[string]Value{"colour": "red"}},
		{ID: "a", Widget: "label", On: map[string]Action{"submit": {}}},
		{ID: "a", Widget: "col", Children: []*Node{{ID: "b", Widget: "text"}, {ID: "b", Widget: "text"}}},
		{ID: "a", Widget: "text", Children: []*Node{{ID: "b", Widget: "text"}}},
		{Widget: "text"},
	}
	for i, b := range bad {
		if _, err := tr.Mount("u", "s", Surface{Kind: "screen"}, b); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	if _, err := tr.Mount("u", "s", Surface{Kind: "screen"}, &Node{ID: "r", Widget: "cmcp.radar", Props: map[string]Value{"range": 5}}); err != nil {
		t.Fatalf("cmcp domain widget refused: %v", err)
	}
	tree, _ := tr.Mount("u", "s", Surface{Kind: "screen"}, vitals())
	before := jsonOf(t, tr.Snapshot("s"))
	err := tr.Apply(tree, []Patch{{Op: OpSetProp, Node: "note", Prop: "text", Value: "changed"}, {Op: OpSetProp, Node: "heal", Prop: "enabled", Value: "nope"}})
	if err == nil {
		t.Fatal("invalid patch accepted")
	}
	if jsonOf(t, tr.Snapshot("s")) != before {
		t.Fatal("a failed Apply changed the tree")
	}
}

func TestEventRouting(t *testing.T) {
	sk, rn := &sink{}, &runner{}
	tr := NewTrees(Options{Events: sk, Commands: rn})
	tree, _ := tr.Mount("pkg:a", "s1", Surface{Kind: "panel"}, vitals())
	if err := tr.Emit(tree, "heal", "click", nil); err != nil {
		t.Fatal(err)
	}
	if err := tr.Emit(tree, "note", "click", nil); err != nil {
		t.Fatal(err)
	}
	if len(rn.cmds) != 1 || rn.cmds[0] != "cast heal" {
		t.Fatalf("commands %v", rn.cmds)
	}
	if len(sk.events) != 1 || sk.events[0].Callback != "cb1" || sk.events[0].Session != "s1" {
		t.Fatalf("callbacks %+v", sk.events)
	}
	if err := tr.Emit(tree, "heal", "submit", nil); err == nil {
		t.Fatal("an undeclared event was accepted")
	}
	if err := tr.Emit(tree, "nobody", "click", nil); err == nil {
		t.Fatal("event to a missing node accepted")
	}
	if err := tr.Emit("t99", "heal", "click", nil); !errors.Is(err, ErrNoTree) {
		t.Fatalf("missing tree: %v", err)
	}
}

func TestWorkspace(t *testing.T) {
	sk := &sink{}
	heads := true
	tr := NewTrees(Options{Events: sk, HasHead: func(string) bool { return heads }})
	no := false
	spec := WorkspaceSpec{
		ID: "object-editor", Title: "Objects", Session: "s1",
		Menus:     []Menu{{Label: "&File", Items: []MenuItem{{Label: "&Save", Cmd: "save", Key: "Ctrl+S"}, {Label: "Revert", Cmd: "revert", Enabled: &no}}}},
		Panes:     PaneLayout{Dir: "row", Sizes: []string{"26c", "1fr"}, Children: []PaneLayout{{ID: "attrs", Node: &Node{ID: "list", Widget: "list", Props: map[string]Value{"rows": []Value{}}}}, {ID: "code", Node: &Node{ID: "ed", Widget: "editor", Props: map[string]Value{"value": ""}, On: map[string]Action{"change": {Callback: "edit"}}}}}},
		StatusBar: []StatusSegment{{ID: "pos", Text: "1:1"}},
		KeyMap:    map[string]string{"Ctrl+S": "save"},
	}
	heads = false
	if _, err := tr.OpenWorkspace("ext:object-editor", "s1", spec); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("headless open: %v", err)
	}
	heads = true
	w, err := tr.OpenWorkspace("ext:object-editor", "s1", spec)
	if err != nil {
		t.Fatal(err)
	}
	tree := w.Tree()
	if s, _ := tr.Snapshot("s1").Tree(tree); s.Surface.Kind != "workspace" {
		t.Fatalf("surface %+v", s.Surface)
	}
	r, err := Solve(tr.Snapshot("s1").Trees[0].Root, 100, 30, Nominal, "tui")
	if err != nil {
		t.Fatal(err)
	}
	if r["pane:attrs"].W != 26 || r[wsMenubar].H != 1 || r[wsStatusbar].Row != 29 {
		t.Fatalf("workspace layout: attrs %+v menubar %+v status %+v", r["pane:attrs"], r[wsMenubar], r[wsStatusbar])
	}
	// Menu commands and the key map become workspace.command; disabled ones do nothing.
	_ = tr.Emit(tree, wsMenubar, "command", "save")
	_ = tr.Emit(tree, wsMenubar, "command", "revert")
	_ = tr.Emit(tree, wsRoot, "key", "Ctrl+S")
	_ = tr.Emit(tree, wsRoot, "key", "F5")
	names := func() (out []string) {
		for _, e := range sk.events {
			out = append(out, e.Name+":"+toS(e.Value))
		}
		return
	}
	if got := names(); !reflect.DeepEqual(got, []string{"workspace.command:save", "workspace.command:save", "workspace.key:F5"}) {
		t.Fatalf("events %v", got)
	}
	if err := w.Enable("revert", true); err != nil {
		t.Fatal(err)
	}
	_ = tr.Emit(tree, wsMenubar, "command", "revert")
	if last := sk.events[len(sk.events)-1]; last.Value != "revert" {
		t.Fatalf("re-enabled command not delivered: %+v", last)
	}
	// Pane changes raise workspace.change and the node's own callback.
	sk.events = nil
	_ = tr.Emit(tree, "ed", "change", "x")
	if got := names(); len(got) != 2 || got[0] != "workspace.change:" || sk.events[1].Callback != "edit" {
		t.Fatalf("change events %v %+v", got, sk.events)
	}
	// Panes, status, focus.
	if err := w.SetPane("code", &Node{ID: "diff", Widget: "diff", Props: map[string]Value{"left": "a", "right": "b"}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Patch("attrs", []Patch{{Op: OpSetProp, Node: "diff", Prop: "left", Value: "z"}}); err == nil {
		t.Fatal("patch outside its pane accepted")
	}
	if err := w.SetStatus("pos", "3:7"); err != nil {
		t.Fatal(err)
	}
	if err := w.Focus("code"); err != nil {
		t.Fatal(err)
	}
	root := tr.Snapshot("s1").Trees[0].Root
	if root.Props["focus"] != "code" {
		t.Fatalf("focus %v", root.Props["focus"])
	}
	// A dialog: done removes it and calls back with the button and values.
	var got string
	var ok bool
	if err := w.Prompt("Name", "obj", func(v string, k bool) { got, ok = v, k }); err != nil {
		t.Fatal(err)
	}
	var dlg NodeID
	for _, c := range tr.Snapshot("s1").Trees[0].Root.Children {
		if c.Widget == "dialog" {
			dlg = c.ID
		}
	}
	r, _ = Solve(tr.Snapshot("s1").Trees[0].Root, 100, 30, Nominal, "tui")
	if !r[dlg].Overlay {
		t.Fatal("dialog not laid out as an overlay")
	}
	if err := tr.Emit(tree, dlg, "done", map[string]Value{"button": "OK", "values": map[string]Value{"value": "sword"}}); err != nil {
		t.Fatal(err)
	}
	if got != "sword" || !ok {
		t.Fatalf("prompt result %q %v", got, ok)
	}
	for _, c := range tr.Snapshot("s1").Trees[0].Root.Children {
		if c.Widget == "dialog" {
			t.Fatal("dialog still mounted")
		}
	}
	sk.events = nil
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if len(tr.Snapshot("s1").Trees) != 0 || len(sk.events) != 1 || sk.events[0].Name != "workspace.closed" {
		t.Fatalf("close: trees %d events %+v", len(tr.Snapshot("s1").Trees), sk.events)
	}
}

func toS(v Value) string {
	s, _ := v.(string)
	return s
}

func TestThemeValidate(t *testing.T) {
	good := Theme{Name: "ops", Tokens: map[string]Value{"color.bg": "#001122", "color.text": "@color.dim", "syn.keyword": "#ffaa00ff"}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Theme{{Tokens: map[string]Value{"colour.bg": "#000000"}}, {Tokens: map[string]Value{"color.bg": "red"}}} {
		if bad.Validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

// A renamed session keeps its trees and data: followers see the trees move to the new name.
func TestRenameSession(t *testing.T) {
	tr := NewTrees(Options{})
	var updates []Update
	tr.Subscribe(func(u Update) { updates = append(updates, u) })
	tree, _ := tr.Mount("pkg:a", "old", Surface{Kind: "panel", Dock: "right"}, vitals())
	tr.Bind(tree, "note", "text", "@gmcp.Char.Vitals.hp")
	tr.SetData("engine", "old", "gmcp", map[string]Value{"Char": map[string]Value{"Vitals": map[string]Value{"hp": 45}}})
	keep, _ := tr.Mount("pkg:b", "other", Surface{Kind: "screen"}, &Node{ID: "x", Widget: "textport"})
	tr.RenameSession("old", "new")
	if _, s, _, _ := tr.TreeInfo(tree); s != "new" {
		t.Fatalf("tree session %q", s)
	}
	if _, s, _, _ := tr.TreeInfo(keep); s != "other" {
		t.Fatal("another session's tree moved")
	}
	if _, ok := tr.Data("new", "gmcp"); !ok {
		t.Fatal("data root did not move")
	}
	if _, ok := tr.Data("old", "gmcp"); ok {
		t.Fatal("data root left under the old name")
	}
	tr.SetData("engine", "new", "gmcp", map[string]Value{"Char": map[string]Value{"Vitals": map[string]Value{"hp": 7}}})
	var s Snapshot
	var err error
	for _, u := range updates {
		if s, err = s.Apply(u); err != nil {
			t.Fatalf("replay seq %d of %s: %v", u.Seq, u.Tree, err)
		}
	}
	if !reflect.DeepEqual(jsonOf(t, s), jsonOf(t, tr.Snapshot(""))) {
		t.Fatal("a follower's snapshot differs after the rename")
	}
	if len(tr.Snapshot("new").Trees) != 1 || len(tr.Snapshot("old").Trees) != 0 {
		t.Fatal("snapshot by session")
	}
}

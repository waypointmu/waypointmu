// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func mustEl(t *testing.T, e *Elements, owner ui.Owner, kind, name, parent string, props map[string]ui.Value) *Element {
	t.Helper()
	el, err := e.Create(owner, kind, name, parent, props)
	if err != nil {
		t.Fatalf("create %s %s: %v", kind, name, err)
	}
	return el
}

func geo(t *testing.T, e *Elements, name, head string) Geometry {
	t.Helper()
	g, err := e.Layout("engine", name, head)
	if err != nil {
		t.Fatalf("layout %s: %v", name, err)
	}
	return g
}

func treeNode(t *testing.T, w *WM, win string, id ui.NodeID) *ui.Node {
	t.Helper()
	ww, ok := w.windows[win]
	if !ok {
		t.Fatalf("no window %s", win)
	}
	ts, ok := w.o.Trees.Tree(ww.Tree)
	if !ok {
		t.Fatalf("no tree for %s", win)
	}
	var found *ui.Node
	var walk func(n *ui.Node)
	walk = func(n *ui.Node) {
		if n.ID == id {
			found = n
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(ts.Root)
	return found
}

func TestElementsOnTheMainArea(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	e := w.Elements()
	mustEl(t, e, game, "Label", "hp", "", map[string]ui.Value{"x": "-20%", "y": 0, "width": "20%", "height": "3c", "text": "HP"})
	n := treeNode(t, w, mainWinFor(game), "e:hp")
	if n == nil || n.Widget != "label" || n.Props["text"] != "HP" || n.Layout.X != "80%" || n.Layout.Y != "0px" {
		t.Fatalf("label node: %+v", n)
	}
	g := geo(t, e, "hp", "")
	if g.X != 640 || g.Y != 0 || g.W != 160 || g.H != 48 || g.Col != 80 || g.Cols != 20 || g.Rows != 3 || !g.Shown {
		t.Fatalf("geometry: %+v", g)
	}
	if _, err := e.Create(game, "gauge", "hp", "", nil); err == nil {
		t.Fatal("a second element took the name hp")
	}
	if _, err := e.Create("pkg:other", "label", "", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Get("pkg:other", "hp"); !errors.Is(err, ErrNotYours) {
		t.Fatalf("another package read hp: %v", err)
	}
	if v, err := e.Prop("engine", "hp", "text"); err != nil || v != "HP" {
		t.Fatalf("the engine reads it: %v %v", v, err)
	}
	if err := e.Set("pkg:other", "hp", map[string]ui.Value{"text": "x"}); !errors.Is(err, ErrNotYours) {
		t.Fatalf("another package wrote hp: %v", err)
	}
}

func TestBoxStretchAndPolicies(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	e := w.Elements()
	mustEl(t, e, game, "hbox", "row", "", map[string]ui.Value{"x": 0, "y": 0, "width": 300, "height": 64})
	mustEl(t, e, game, "label", "a", "row", nil)
	mustEl(t, e, game, "label", "b", "row", map[string]ui.Value{"stretch": 2})
	mustEl(t, e, game, "label", "c", "row", map[string]ui.Value{"hPolicy": "fixed", "width": 60, "vPolicy": "fixed", "height": 16})
	for name, want := range map[string][4]float64{"a": {0, 0, 80, 64}, "b": {80, 0, 160, 64}, "c": {240, 0, 60, 16}} {
		g := geo(t, e, name, "gui")
		if [4]float64{g.X, g.Y, g.W, g.H} != want {
			t.Errorf("%s: %+v, want %v", name, g, want)
		}
	}
	mustEl(t, e, game, "vbox", "col", "", map[string]ui.Value{"x": 400, "y": 0, "width": 100, "height": 200})
	mustEl(t, e, game, "label", "top", "col", map[string]ui.Value{"vPolicy": "fixed", "height": 40})
	mustEl(t, e, game, "label", "mid", "col", nil)
	mustEl(t, e, game, "label", "bot", "col", map[string]ui.Value{"vstretch": 3})
	for name, want := range map[string][4]float64{"top": {400, 0, 100, 40}, "mid": {400, 40, 100, 40}, "bot": {400, 80, 100, 120}} {
		g := geo(t, e, name, "gui")
		if [4]float64{g.X, g.Y, g.W, g.H} != want {
			t.Errorf("%s: %+v, want %v", name, g, want)
		}
	}
	// a terminal head with its own cell size solves the same constraints in its cells
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 80, H: 24, CellW: 10, CellH: 20})
	if g := geo(t, e, "b", "tui"); g.X != 80 || g.W != 160 || g.Col != 8 || g.Cols != 16 {
		t.Fatalf("b on the terminal: %+v", g)
	}
}

func TestHideDeleteAndEvents(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "container", "box", "", map[string]ui.Value{"width": 200, "height": 100})
	mustEl(t, e, game, "label", "in", "box", nil)
	var got []ElementEvent
	if _, err := e.On(game, "t", "", "*", func(ev ElementEvent) { got = append(got, ev) }); err != nil {
		t.Fatal(err)
	}
	if err := e.Set(game, "box", map[string]ui.Value{"hidden": true}); err != nil {
		t.Fatal(err)
	}
	if e.Shown("in") || geo(t, e, "in", "").Shown {
		t.Fatal("a child of a hidden container is shown")
	}
	// hiding the box hides the box and the label in it: one hide event each, then the change
	var changes, hides []ElementEvent
	for _, ev := range got {
		switch ev.Name {
		case "change":
			changes = append(changes, ev)
		case "hide":
			hides = append(hides, ev)
		}
	}
	if len(changes) != 1 || changes[0].Element != "box" || !slices.Equal(changes[0].Props, []string{"hidden"}) || changes[0].By != game {
		t.Fatalf("change event: %+v", got)
	}
	if len(hides) != 2 || hides[0].Element != "box" || hides[1].Element != "in" {
		t.Fatalf("hide events: %+v", hides)
	}
	got = nil
	err := e.Batch(func() error {
		_ = e.Set(game, "in", map[string]ui.Value{"text": "a"})
		_ = e.Set(game, "in", map[string]ui.Value{"tip": "b"})
		_ = e.Set(game, "in", map[string]ui.Value{"text": "c"})
		return nil
	})
	if err != nil || len(got) != 1 || !slices.Equal(got[0].Props, []string{"text", "tip"}) {
		t.Fatalf("a batch is one change event: %+v %v", got, err)
	}
	got = nil
	if err := e.Delete(game, "box"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Element != "in" || got[1].Element != "box" || got[0].Name != "delete" {
		t.Fatalf("delete events, children first: %+v", got)
	}
	if _, ok := e.Exists("in"); ok {
		t.Fatal("the child outlived its parent")
	}
	if _, ok := w.windows[mainWinFor(game)]; ok {
		t.Fatal("the empty main layer is still open")
	}
}

func TestHeadEventsReachSubscribers(t *testing.T) {
	w, trees, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "label", "btn", "", nil)
	if n := treeNode(t, w, mainWinFor(game), "e:btn"); len(n.On) != 0 {
		t.Fatalf("an unheard label offers events: %+v", n.On)
	}
	var clicks []ui.Value
	if _, err := e.On(game, "t", "btn", "click", func(ev ElementEvent) { clicks = append(clicks, ev.Value) }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.On(game, "t", "btn", "submit", nil); err == nil {
		t.Fatal("a label has no submit event")
	}
	if err := trees.Emit(w.windows[mainWinFor(game)].Tree, "e:btn", "click", 1); err != nil {
		t.Fatal(err)
	}
	if len(clicks) != 1 || clicks[0] != 1.0 {
		t.Fatalf("click: %v", clicks)
	}
	// an editor keeps what the user typed
	mustEl(t, e, game, "editor", "ed", "", nil)
	var ch []ElementEvent
	e.On(game, "t", "ed", "change", func(ev ElementEvent) { ch = append(ch, ev) })
	if err := trees.Emit(w.windows[mainWinFor(game)].Tree, "e:ed", "change", "hello"); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.Prop(game, "ed", "value"); v != "hello" || len(ch) != 1 || ch[0].By != "" {
		t.Fatalf("editor value %v, events %+v", v, ch)
	}
	e.OffBy("t")
	if n := treeNode(t, w, mainWinFor(game), "e:btn"); len(n.On) != 0 {
		t.Fatalf("events still offered after the subscriptions went: %+v", n.On)
	}
}

func TestMoveRaiseAndOwners(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "container", "a", "", nil)
	mustEl(t, e, game, "container", "b", "a", nil)
	if err := e.Move(game, "a", "b", -1); err == nil {
		t.Fatal("an element went inside its own child")
	}
	mustEl(t, e, game, "label", "x", "", nil)
	mustEl(t, e, game, "label", "y", "", nil)
	order := func() []ui.NodeID {
		var ids []ui.NodeID
		for _, c := range treeNode(t, w, mainWinFor(game), "layer").Children {
			ids = append(ids, c.ID)
		}
		return ids
	}
	if got := order(); !slices.Equal(got, []ui.NodeID{"e:a", "e:x", "e:y"}) {
		t.Fatalf("stacking: %v", got)
	}
	e.Raise(game, "a")
	e.Lower(game, "y")
	if got := order(); !slices.Equal(got, []ui.NodeID{"e:y", "e:x", "e:a"}) {
		t.Fatalf("after raise a, lower y: %v", got)
	}
	if err := e.Move(game, "x", "a", 0); err != nil {
		t.Fatal(err)
	}
	if anc, _ := e.Ancestors(game, "x"); !slices.Equal(anc, []string{"a"}) {
		t.Fatalf("ancestors: %v", anc)
	}
	if kids, _ := e.Children(game, "a"); !slices.Equal(kids, []string{"x", "b"}) {
		t.Fatalf("children: %v", kids)
	}
	w.CloseOwner(game)
	if len(e.els) != 0 || len(w.Windows("engine")) != 1 {
		t.Fatalf("after the package unloaded: %d elements, windows %v", len(e.els), w.Windows("engine"))
	}
}

func TestWindowElements(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 40})
	e := w.Elements()
	mustEl(t, e, game, "UserWindow", "side", "", map[string]ui.Value{"surface": "dock", "dock": "right", "width": "25%", "title": "Side"})
	mustEl(t, e, game, "label", "inside", "side", map[string]ui.Value{"y": 16, "height": 32})
	if _, err := e.Create(game, "window", "w2", "side", nil); err == nil {
		t.Fatal("a window took a parent")
	}
	win := w.windows[elWinID("side")]
	if win == nil || win.Spec.Surface != Dock || win.Spec.Dock != "right" || win.Spec.Title != "Side" || win.Spec.Size.W != "25%" {
		t.Fatalf("window: %+v", win)
	}
	g := geo(t, e, "inside", "gui")
	if g.X != 75*8 || g.Y != 16 || g.W != 25*8 || g.H != 32 {
		t.Fatalf("label in a docked window: %+v", g)
	}
	if g := geo(t, e, "side", "gui"); g.X != 600 || g.W != 200 || g.H != 640 {
		t.Fatalf("the window itself: %+v", g)
	}
	e.Set(game, "side", map[string]ui.Value{"hidden": true})
	if !w.windows[elWinID("side")].Hidden || geo(t, e, "inside", "gui").Shown {
		t.Fatal("hiding the window element hides the WM window")
	}
	mustEl(t, e, game, "adjustable", "adj", "", map[string]ui.Value{"x": "10%", "y": 2, "width": 200, "height": 100})
	if win := w.windows[elWinID("adj")]; win.Spec.Surface != Float || win.Spec.At == nil || win.Spec.At.X != "10%" {
		t.Fatalf("adjustable floats at its x, y: %+v", win.Spec)
	}
}

func TestGaugeFillAndText(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 80, H: 24})
	e := w.Elements()
	mustEl(t, e, game, "gauge", "hp", "", map[string]ui.Value{"x": 0, "y": 0, "width": "10c", "height": "1c",
		"value": 45, "max": 60, "min": 0, "text": "HP {value}/{max} ({pct}%)"})
	if v, _ := e.Prop(game, "hp", "frac"); v != 0.75 {
		t.Fatalf("frac: %v", v)
	}
	n := treeNode(t, w, mainWinFor(game), "e:hp")
	if n.Props["frac"] != 0.75 || n.Props["dir"] != "ltr" || n.Props["orientation"] != "horizontal" || n.Props["text"] != "HP 45/60 (75%)" {
		t.Fatalf("gauge node: %+v", n.Props)
	}
	gv, err := e.Gauge(game, "hp", "tui")
	if err != nil {
		t.Fatal(err)
	}
	if gv.Fill.Cols != 8 || gv.Fill.W != 60 || len(gv.Bar) != 1 || gv.Bar[0] != "███████▌  " {
		t.Fatalf("gauge view: %+v %q", gv.Fill, gv.Bar)
	}
	e.Set(game, "hp", map[string]ui.Value{"orientation": "goofy", "value": 30})
	gv, _ = e.Gauge(game, "hp", "tui")
	if gv.Dir != "rtl" || gv.Fill.Col != 5 || gv.Bar[0] != "     █████" {
		t.Fatalf("goofy: %+v %q", gv.Fill, gv.Bar)
	}
	if b := GaugeBar(0.5, 2, 4, "btt"); b[0] != "  " || b[2] != "██" || b[3] != "██" {
		t.Fatalf("vertical bar: %q", b)
	}
	if e.Set(game, "hp", map[string]ui.Value{"frac": 1}) == nil {
		t.Fatal("frac written")
	}
}

func TestToggleButtonAndMenus(t *testing.T) {
	w, trees, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "button", "b", "", map[string]ui.Value{"text": "Off", "toggle": true, "downText": "On"})
	var evs []ElementEvent
	e.On(game, "t", "b", "*", func(ev ElementEvent) { evs = append(evs, ev) })
	tree := w.windows[mainWinFor(game)].Tree
	if err := trees.Emit(tree, "e:b", "click", nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.Prop(game, "b", "state"); v != "down" || treeNode(t, w, mainWinFor(game), "e:b").Props["text"] != "On" {
		t.Fatalf("after a click: state %v", v)
	}
	if len(evs) != 2 || evs[0].Name != "change" || evs[1].Name != "click" || evs[1].Value != "down" {
		t.Fatalf("toggle events: %+v", evs)
	}
	if err := e.Set(game, "b", map[string]ui.Value{"menu": []ui.Value{map[string]ui.Value{"label": "x"}, "bad"}}); err == nil {
		t.Fatal("a bad menu item was accepted")
	}
	mustEl(t, e, game, "label", "l", "", map[string]ui.Value{"menu": []ui.Value{
		map[string]ui.Value{"label": "Copy"},
		map[string]ui.Value{"label": "More", "items": []ui.Value{map[string]ui.Value{"label": "Clear", "id": "clr"}, map[string]ui.Value{"label": "Save"}}},
	}})
	m, _ := e.Prop(game, "l", "menu")
	items := m.([]ui.Value)
	if items[0].(map[string]ui.Value)["id"] != "Copy" || items[1].(map[string]ui.Value)["items"].([]ui.Value)[1].(map[string]ui.Value)["id"] != "More/Save" {
		t.Fatalf("menu ids: %+v", items)
	}
	n := treeNode(t, w, mainWinFor(game), "e:l")
	if n.On["menu"].Callback == "" || n.Props["menu"] == nil {
		t.Fatalf("a label with a menu offers it: %+v", n)
	}
	var picked ui.Value
	e.On(game, "t", "l", "menu", func(ev ElementEvent) { picked = ev.Value })
	trees.Emit(tree, "e:l", "menu", "More/Save")
	if picked != "More/Save" {
		t.Fatalf("picked %v", picked)
	}
}

// reserve puts an inset on the owner's main layer, open even with nothing on it, patched when it
// changes and gone with the owner.
func TestElementsReserve(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	e := w.Elements()
	op, ok := APIOpNamed("reserve")
	if !ok {
		t.Fatal("no reserve op")
	}
	do := func(arg any) error {
		_, err := Do(e, op, Call{Owner: game, Args: []any{arg}})
		return err
	}
	inset := func() any { return treeNode(t, w, mainWinFor(game), "layer").Props["inset"] }
	if err := do(map[string]any{"top": 40.0, "right": 200.0}); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(inset()); got != "map[bottom:0 left:0 right:200 top:40]" {
		t.Fatalf("inset %s", got)
	}
	mustEl(t, e, game, "label", "a", "", map[string]ui.Value{"text": "x"})
	if err := do(nil); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(inset()); got != "map[bottom:0 left:0 right:0 top:0]" {
		t.Fatalf("cleared %s", got)
	}
	if do(map[string]any{"top": -1.0}) == nil || do(map[string]any{"middle": 1.0}) == nil {
		t.Fatal("a bad size was taken")
	}
	if err := do(map[string]any{"left": 8.0}); err != nil {
		t.Fatal(err)
	}
	e.DeleteOwner(game)
	if _, open := w.windows[mainWinFor(game)]; open {
		t.Fatal("the layer outlived its owner")
	}
}

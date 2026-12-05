// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// L3: a state's overrides are drawn while the state holds and dropped after.
func TestStateOverridesWhileHeld(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	e := w.Elements()
	mustEl(t, e, game, "label", "b", "", map[string]ui.Value{"x": 0, "y": 0, "width": 10, "height": 2, "text": "plain",
		"states": map[string]ui.Value{"hover": map[string]ui.Value{"text": "lit"}, "focus": map[string]ui.Value{"tip": "f"}}})
	if n := treeNode(t, w, mainWinFor(game), "e:b"); n.Props["text"] != "plain" {
		t.Fatalf("before: %+v", n.Props)
	}
	if err := e.SetState(game, "b", "hover", true); err != nil {
		t.Fatal(err)
	}
	if n := treeNode(t, w, mainWinFor(game), "e:b"); n.Props["text"] != "lit" {
		t.Fatalf("hover override not drawn: %+v", n.Props)
	}
	if err := e.SetState(game, "b", "hover", false); err != nil {
		t.Fatal(err)
	}
	if n := treeNode(t, w, mainWinFor(game), "e:b"); n.Props["text"] != "plain" {
		t.Fatalf("hover override kept after release: %+v", n.Props)
	}
	// only the four names; a bad override is refused at Set
	if err := e.SetState(game, "b", "active", true); err == nil {
		t.Fatal("unknown state accepted")
	}
	if err := e.Set(game, "b", map[string]ui.Value{"states": map[string]ui.Value{"hover": map[string]ui.Value{"nosuch": 1}}}); err == nil {
		t.Fatal("unknown prop in an override accepted")
	}
}

// L4: change fires for a bound prop when its value changes (not on a repeat), and show and hide
// fire as an element enters and leaves the visible tree.
func TestBoundChangeShowHide(t *testing.T) {
	w, trees, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "gauge", "hp", "", map[string]ui.Value{"x": 0, "y": 0, "width": 10, "height": 1, "max": 100})
	if err := e.Bind(game, "hp", "value", "gmcp:Char.Vitals.hp"); err != nil {
		t.Fatal(err)
	}
	var got []ElementEvent
	if _, err := e.On(game, "t", "hp", "*", func(ev ElementEvent) { got = append(got, ev) }); err != nil {
		t.Fatal(err)
	}
	set := func(v float64) {
		if err := trees.SetData("engine", "s1", "gmcp", map[string]ui.Value{"Char": map[string]ui.Value{"Vitals": map[string]ui.Value{"hp": v}}}); err != nil {
			t.Fatal(err)
		}
	}
	count := func(name string) (n int) {
		for _, ev := range got {
			if ev.Name == name {
				n++
			}
		}
		return
	}
	set(40)
	if count("change") != 1 || !slices.Equal(got[0].Props, []string{"value"}) {
		t.Fatalf("bound change: %+v", got)
	}
	got = nil
	set(40) // the same value again is no change
	if count("change") != 0 {
		t.Fatalf("repeat value raised change: %+v", got)
	}
	set(55)
	if count("change") != 1 {
		t.Fatalf("second change: %+v", got)
	}
	// visibility: hide then show; the change and the visibility events come in either order
	mustEl(t, e, game, "label", "tip", "", map[string]ui.Value{"x": 0, "y": 2, "width": 10, "height": 1, "text": "t"})
	got = nil
	var all []ElementEvent
	if _, err := e.On(game, "t2", "tip", "*", func(ev ElementEvent) { all = append(all, ev) }); err != nil {
		t.Fatal(err)
	}
	if err := e.Set(game, "tip", map[string]ui.Value{"hidden": true}); err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || !hasEvent(all, "change") || !hasEvent(all, "hide") {
		t.Fatalf("hide: %+v", all)
	}
	all = nil
	if err := e.Set(game, "tip", map[string]ui.Value{"hidden": false}); err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || !hasEvent(all, "show") {
		t.Fatalf("show: %+v", all)
	}
	if _, err := e.On(game, "t3", "tip", "show", func(ElementEvent) {}); err != nil {
		t.Fatalf("show is an event of every kind: %v", err)
	}
}

// L7: a button's state prop is up or down, and a binding drives it.
func TestButtonStateBinding(t *testing.T) {
	w, trees, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "button", "mute", "", map[string]ui.Value{"x": 0, "y": 0, "width": 10, "height": 1, "text": "MUTE", "toggle": true})
	if err := e.Set(game, "mute", map[string]ui.Value{"state": "sideways"}); err == nil {
		t.Fatal("bad button state accepted")
	}
	if err := e.Bind(game, "mute", "state", "data:audio.muted"); err != nil {
		t.Fatal(err)
	}
	if err := trees.SetData(game, "s1", DataRoot(game), map[string]ui.Value{"audio": map[string]ui.Value{"muted": "down"}}); err != nil {
		t.Fatal(err)
	}
	if n := treeNode(t, w, mainWinFor(game), "e:mute"); n.Props["state"] != "down" {
		t.Fatalf("bound state not drawn: %+v", n.Props)
	}
	if err := trees.SetData(game, "s1", DataRoot(game), map[string]ui.Value{"audio": map[string]ui.Value{"muted": "up"}}); err != nil {
		t.Fatal(err)
	}
	if n := treeNode(t, w, mainWinFor(game), "e:mute"); n.Props["state"] != "up" {
		t.Fatalf("bound state follows the data: %+v", n.Props)
	}
}

// L6: a textport is always drawn; visible false is ignored with one warning per attempt.
func TestTextportAlwaysDrawn(t *testing.T) {
	var warnings []string
	old := TextportWarn
	TextportWarn = func(msg string) { warnings = append(warnings, msg) }
	defer func() { TextportWarn = old }()

	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 160, H: 48})
	tp := node("tp", "textport", map[string]ui.Value{"variants": map[string]ui.Value{"gui": map[string]ui.Value{"visible": false}}})
	w.OpenWindow(game, WindowSpec{ID: "w"}, node("r", "stack", nil, tp))
	_, vs, _, err := w.Views("gui")
	if err != nil {
		t.Fatal(err)
	}
	var got *ui.Node
	for _, v := range vs {
		if v.Window == "w" {
			got = v.Root.Children[0]
		}
	}
	if got == nil || got.Layout.Hidden {
		t.Fatalf("textport hidden: %+v", got)
	}
	if len(warnings) != 1 {
		t.Fatalf("one warning per attempt: %v", warnings)
	}
	if _, _, _, err := w.Views("gui"); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 2 {
		t.Fatalf("second attempt warns again: %v", warnings)
	}
}

// L8: the gauge's orientation prop has one name and the same values in the catalogue and kinds.go.
func TestGaugeOrientationOneName(t *testing.T) {
	k, ok := KindOfElement("gauge")
	if !ok {
		t.Fatal("no gauge kind")
	}
	p, _ := k.Prop("orientation")
	if !slices.Equal(p.Enum, []string{"horizontal", "vertical", "goofy", "batty"}) {
		t.Fatalf("kinds.go orientation: %v", p.Enum)
	}
}

func hasEvent(evs []ElementEvent, name string) bool {
	for _, ev := range evs {
		if ev.Name == name {
			return true
		}
	}
	return false
}

// The wm API ops behind wpmu.ui.el.bind and wpmu.ui.el.setState.
func TestElementBindAndStateOps(t *testing.T) {
	w, trees, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "label", "b", "", map[string]ui.Value{"x": 0, "y": 0, "width": 10, "height": 1, "text": "plain",
		"states": map[string]ui.Value{"focus": map[string]ui.Value{"tip": "focused"}}})
	// text is bound below, and a bound prop takes its data value over a state's override of it
	bop, ok := APIOpNamed("bind")
	if !ok {
		t.Fatal("no bind op")
	}
	if _, err := Do(e, bop, Call{Owner: game, Args: []any{"b", "text", "data:ui.title"}}); err != nil {
		t.Fatal(err)
	}
	if err := trees.SetData(game, "s1", DataRoot(game), map[string]ui.Value{"ui": map[string]ui.Value{"title": "bound"}}); err != nil {
		t.Fatal(err)
	}
	if n := treeNode(t, w, mainWinFor(game), "e:b"); n.Props["text"] != "bound" {
		t.Fatalf("bound text: %+v", n.Props)
	}
	sop, ok := APIOpNamed("setState")
	if !ok {
		t.Fatal("no setState op")
	}
	if _, err := Do(e, sop, Call{Owner: game, Args: []any{"b", "focus", true}}); err != nil {
		t.Fatal(err)
	}
	if n := treeNode(t, w, mainWinFor(game), "e:b"); n.Props["tip"] != "focused" {
		t.Fatalf("focus state not drawn: %+v", n.Props)
	}
}

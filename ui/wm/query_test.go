// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

func TestFindAndSelectors(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "adjustable", "side", "", nil)
	mustEl(t, e, game, "vbox", "bars", "side", nil)
	mustEl(t, e, game, "gauge", "hp", "bars", map[string]ui.Value{"class": "vital red", "orientation": "vertical"})
	mustEl(t, e, game, "gauge", "mp", "bars", map[string]ui.Value{"class": "vital"})
	mustEl(t, e, game, "label", "hpText", "side", map[string]ui.Value{"class": "vital"})
	mustEl(t, e, "pkg:other", "gauge", "theirs", "", map[string]ui.Value{"class": "vital"})
	find := func(owner ui.Owner, q Query) []string {
		t.Helper()
		got, err := e.Find(owner, q)
		if err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		return got
	}
	for _, c := range []struct {
		q    Query
		want []string
	}{
		{Query{Kind: "gauge"}, []string{"hp", "mp"}},
		{Query{Kind: "Gauge", Owner: game}, []string{"hp", "mp"}},
		{Query{Name: "hp*"}, []string{"hp", "hpText"}},
		{Query{Parent: "bars"}, []string{"hp", "mp"}},
		{Query{Within: "side", Kind: "label"}, []string{"hpText"}},
		{Query{Selector: "vbox > gauge.vital"}, []string{"hp", "mp"}},
		{Query{Selector: "adjustable .vital"}, []string{"hp", "mp", "hpText"}},
		{Query{Selector: "adjustable > .vital"}, []string{"hpText"}},
		{Query{Selector: "gauge.red"}, []string{"hp"}},
		{Query{Selector: "gauge[orientation=vertical]"}, []string{"hp"}},
		{Query{Selector: "gauge[orientation!=vertical]"}, []string{"mp"}},
		{Query{Selector: "#mp"}, []string{"mp"}},
		{Query{Selector: "*[owner=pkg:fs] > vbox"}, []string{"bars"}},
	} {
		if got := find(game, c.q); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.q, got, c.want)
		}
	}
	if got := find("engine", Query{Selector: ".vital"}); len(got) != 4 {
		t.Fatalf("the engine sees every package's: %v", got)
	}
	for _, bad := range []string{"nosuchkind", "gauge[", "label#", ""} {
		if _, err := e.Find(game, Query{Selector: bad}); err == nil && bad != "" {
			t.Errorf("selector %q accepted", bad)
		}
	}
}

func TestTreeAndUpdate(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	e := w.Elements()
	mustEl(t, e, game, "hbox", "row", "", map[string]ui.Value{"width": 200, "height": 20})
	mustEl(t, e, game, "label", "a", "row", nil)
	mustEl(t, e, game, "label", "b", "row", nil)
	tr, err := e.Tree(game, "row", "")
	if err != nil || len(tr) != 1 || len(tr[0].Children) != 2 || tr[0].Children[1].Layout.X != 100 || tr[0].Props["width"] != "200px" {
		t.Fatalf("tree: %+v %v", tr, err)
	}
	var evs []ElementEvent
	e.On(game, "t", "", "change", func(ev ElementEvent) { evs = append(evs, ev) })
	ups := 0
	cancel := w.o.Trees.Subscribe(func(ui.Update) { ups++ })
	defer cancel()
	err = e.Update(game, []Change{{Name: "a", Props: map[string]ui.Value{"text": "A", "stretch": 3}}, {Name: "b", Props: map[string]ui.Value{"text": "B"}}})
	if err != nil || len(evs) != 2 || ups != 1 {
		t.Fatalf("update: %v, %d events, %d tree updates", err, len(evs), ups)
	}
	if g := geo(t, e, "a", ""); g.W != 150 {
		t.Fatalf("relaid: %+v", g)
	}
	if err := e.Update(game, []Change{{Name: "a", Props: map[string]ui.Value{"stretch": "x"}}}); err == nil {
		t.Fatal("a bad update passed")
	}
}

func TestSharedFields(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "gauge", "hp", "", nil)
	mustEl(t, e, game, "label", "other", "", nil)
	var evs []ElementEvent
	e.On(game, "t", "hp", "change", func(ev ElementEvent) { evs = append(evs, ev) })
	// a write of a name that is no property is a shared field
	if err := e.Set(game, "hp", map[string]ui.Value{"meta": map[string]any{"colours": []any{"green", "yellow"}}, "value": 5}); err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || !slices.Equal(evs[0].Props, []string{"value"}) || !slices.Equal(evs[0].Fields, []string{"meta"}) {
		t.Fatalf("one change event for props and fields: %+v", evs)
	}
	// in place, deep inside (a nested proxy's write)
	if err := e.SetField(game, "hp", "meta", []any{"colours", 1}, "red", "lua"); err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := e.Field(game, "hp", "meta", []any{"colours", 1}); !ok || v != "red" {
		t.Fatalf("nested read: %v %v", v, ok)
	}
	if err := e.SetField(game, "hp", "meta", []any{"colours", 2}, "blue", "js"); err != nil {
		t.Fatal(err)
	}
	fs, _ := e.Fields("engine", "hp")
	if fs["meta"].Lang != "js" || fs["meta"].By != game || len(fs["meta"].Value.(map[string]ui.Value)["colours"].([]ui.Value)) != 3 {
		t.Fatalf("fields: %+v", fs)
	}
	// references to elements, refusals
	if err := e.SetField(game, "hp", "partner", nil, ElementRef("other"), "go"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := e.Field(game, "hp", "partner", nil); func() bool { n, ok := RefName(v); return !ok || n != "other" }() {
		t.Fatalf("ref: %v", v)
	}
	if err := e.SetField(game, "hp", "partner", nil, ElementRef("gone"), "go"); !errors.Is(err, ErrNoElement) {
		t.Fatalf("a ref to nothing: %v", err)
	}
	if err := e.Set(game, "hp", map[string]ui.Value{"_cache": 1}); err == nil {
		t.Fatal("a wrapper-private field reached Go")
	}
	if err := e.SetField(game, "hp", "value", nil, 1, "go"); err == nil {
		t.Fatal("a property written as a field")
	}
	if err := e.SetField(game, "hp", "big", nil, strings.Repeat("x", FieldLimit), "go"); !errors.Is(err, ErrFieldLimit) {
		t.Fatalf("over the limit: %v", err)
	}
	if err := e.SetField(game, "hp", "meta", nil, nil, "go"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.Field(game, "hp", "meta", nil); ok {
		t.Fatal("a nil write did not remove the field")
	}
	if got, _ := e.Find(game, Query{Selector: "gauge[partner]"}); !slices.Equal(got, []string{"hp"}) {
		t.Fatalf("selector on a field: %v", got)
	}
}

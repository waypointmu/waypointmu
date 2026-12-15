// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func mapRooms(ids ...string) []Value {
	out := []Value{}
	for _, id := range ids {
		out = append(out, map[string]Value{"id": id, "x": 1.0})
	}
	return out
}

func TestMergeProp(t *testing.T) {
	root := &Node{ID: "m", Widget: "mapview", Props: map[string]Value{"rooms": mapRooms("a", "b", "c")}}
	p := Patch{Op: OpMergeProp, Node: "m", Prop: "rooms", Value: map[string]Value{
		"remove": []Value{"a", "nothing"},
		"set":    []Value{map[string]Value{"id": "c", "x": 9.0}, map[string]Value{"id": "d"}},
	}}
	root, err := applyPatch(root, p)
	if err != nil {
		t.Fatal(err)
	}
	want := []Value{map[string]Value{"id": "b", "x": 1.0}, map[string]Value{"id": "c", "x": 9.0}, map[string]Value{"id": "d"}}
	if !reflect.DeepEqual(root.Props["rooms"], want) {
		t.Fatalf("%v", root.Props["rooms"])
	}
	p.Prop, p.Value = "markers", map[string]Value{"set": []Value{map[string]Value{"id": "you"}}}
	if root, err = applyPatch(root, p); err != nil || len(root.Props["markers"].([]Value)) != 1 {
		t.Fatalf("a missing list starts empty: %v", err)
	}
	for _, bad := range []Value{"x", map[string]Value{"set": "x"}, map[string]Value{"set": []Value{map[string]Value{"x": 1.0}}}, map[string]Value{"remove": []Value{1.0}}} {
		p.Value = bad
		if _, err := applyPatch(root, p); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestMapviewLimits(t *testing.T) {
	many := make([]Value, MaxMapMarkers+1)
	for i := range many {
		many[i] = map[string]Value{"id": fmt.Sprint(i)}
	}
	ids := make([]Value, MaxMapHighlight+1)
	for name, c := range map[string]struct {
		props map[string]Value
		says  string
	}{
		"too many":   {map[string]Value{"markers": many}, "at most 5000"},
		"no id":      {map[string]Value{"rooms": []Value{map[string]Value{"x": 1.0}}}, "needs an id"},
		"long id":    {map[string]Value{"rooms": mapRooms(strings.Repeat("a", MaxMapID+1))}, "needs an id"},
		"twice":      {map[string]Value{"rooms": mapRooms("a", "a")}, "twice"},
		"coordinate": {map[string]Value{"rooms": []Value{map[string]Value{"id": "a", "y": "north"}}}, "must be a number"},
		"far":        {map[string]Value{"labels": []Value{map[string]Value{"id": "a", "z": 1e9}}}, "must be a number"},
		"highlight":  {map[string]Value{"highlight": map[string]Value{"ids": ids}}, "highlighted"},
	} {
		err := validateNode(&Node{ID: "m", Widget: "mapview", Props: c.props})
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := validateNode(&Node{ID: "m", Widget: "mapview", Props: map[string]Value{"rooms": mapRooms("a", "b"), "cell": 40.0, "alt": "Map"}}); err != nil {
		t.Fatal(err)
	}
}

// A scene change reaches followers as the small patch, and a follower that applies it has the model's scene.
func TestMergePropFollows(t *testing.T) {
	tr := NewTrees(Options{})
	var ups []Update
	tr.Subscribe(func(u Update) { ups = append(ups, u) })
	id, err := tr.Mount("o", "s", Surface{}, &Node{ID: "m", Widget: "mapview", Props: map[string]Value{"rooms": mapRooms("a", "b")}})
	if err != nil {
		t.Fatal(err)
	}
	before := tr.Snapshot("s")
	if err := tr.Apply(id, []Patch{{Op: OpMergeProp, Node: "m", Prop: "rooms", Value: map[string]Value{"set": []Value{map[string]Value{"id": "c"}}}}}); err != nil {
		t.Fatal(err)
	}
	last := ups[len(ups)-1]
	if last.Patches[0].Op != OpMergeProp || len(last.Patches[0].Value.(map[string]Value)["set"].([]Value)) != 1 {
		t.Fatalf("%+v", last)
	}
	after, err := before.Apply(last)
	if err != nil || !reflect.DeepEqual(after, tr.Snapshot("s")) {
		t.Fatalf("%v", err)
	}
	// one that breaks the scene changes nothing
	if err := tr.Apply(id, []Patch{{Op: OpMergeProp, Node: "m", Prop: "rooms", Value: map[string]Value{"set": []Value{map[string]Value{"id": "d", "x": "no"}}}}}); err == nil {
		t.Fatal("bad coordinate accepted")
	}
	if !reflect.DeepEqual(after, tr.Snapshot("s")) {
		t.Fatal("a failed patch changed the scene")
	}
}

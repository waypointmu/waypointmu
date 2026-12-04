// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"slices"
	"testing"
)

func TestAPIOps(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	call := func(name string, args ...any) any {
		t.Helper()
		op, ok := APIOpNamed(name)
		if !ok {
			t.Fatalf("no op %s", name)
		}
		v, err := Do(e, op, Call{Owner: game, By: "t", Lang: "lua", Args: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return v
	}
	if LuaName("elementsAt") != "elements_at" || LuaName("setField") != "set_field" {
		t.Fatal("snake case")
	}
	if _, ok := APIOpNamed("save_layout"); !ok {
		t.Fatal("ops answer to their Lua names")
	}
	call("create", "vbox", "box", map[string]any{})
	name := call("create", "Gauge", "", map[string]any{"parent": "box", "value": 3.0, "note": "hi"})
	if name != "gauge1" {
		t.Fatalf("auto name: %v", name)
	}
	if v := call("get", "gauge1", "note"); v != "hi" {
		t.Fatalf("a field given at create: %v", v)
	}
	if got := call("find", "vbox > gauge").([]string); !slices.Equal(got, []string{"gauge1"}) {
		t.Fatalf("find by selector string: %v", got)
	}
	call("set_field", "gauge1", "meta", map[string]any{"c": []any{"a", "b"}})
	call("set_field", "gauge1", "meta", "z", "c.1")
	if v := call("field", "gauge1", "meta", []any{"c", 1.0}); v != "z" {
		t.Fatalf("path as a string and as a list: %v", v)
	}
	var got []ElementEvent
	op, _ := APIOpNamed("on")
	id, err := Do(e, op, Call{Owner: game, By: "t", Args: []any{"gauge1", "change", nil}, Fn: func(a ...any) error {
		got = append(got, a[0].(ElementEvent))
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	bop, _ := APIOpNamed("batch")
	if _, err := Do(e, bop, Call{Owner: game, Fn: func(...any) error {
		call("set", "gauge1", map[string]any{"value": 4.0})
		call("set", "gauge1", map[string]any{"max": 8.0})
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !slices.Equal(got[0].Props, []string{"max", "value"}) {
		t.Fatalf("batched events: %+v", got)
	}
	if fid := float64(id.(int)); call("off", fid) != true || call("off", fid) != false {
		t.Fatal("off")
	}
	if info := call("info", "gauge1").(map[string]any); info["parent"] != "box" || info["mine"] != true {
		t.Fatalf("info: %v", info)
	}
	if call("info", "nothing") != nil {
		t.Fatal("info of a free name")
	}
}

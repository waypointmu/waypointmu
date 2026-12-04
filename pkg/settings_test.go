// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestParseSettings(t *testing.T) {
	specs, err := ParseSettings(json.RawMessage(`[
	  {"key": "room_size", "type": "int", "default": 3, "label": "Room size", "min": 1, "max": 9},
	  {"key": "show_exits", "type": "bool", "default": true},
	  {"key": "style", "type": "enum", "choices": ["plain", "fancy"]},
	  {"key": "accent", "type": "color", "default": "#FC6"},
	  {"key": "token", "type": "string", "secret": true},
	  {"key": "scale", "type": "number", "default": 1.5, "min": 0.5, "perWorld": true},
	  {"key": "level", "type": "int", "min": 5}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		typ string
		def any
	}{{SettingInt, int64(3)}, {SettingBool, true}, {SettingChoice, "plain"}, {SettingColour, "#ffcc66"},
		{SettingString, ""}, {SettingNumber, 1.5}, {SettingInt, int64(5)}}
	for i, w := range want {
		if specs[i].Type != w.typ || specs[i].Default != w.def {
			t.Errorf("%s: %s %#v, want %s %#v", specs[i].Key, specs[i].Type, specs[i].Default, w.typ, w.def)
		}
	}
	if !specs[4].Secret || !specs[5].PerWorld || specs[0].Range() != "1 to 9" || specs[0].Title() != "Room size" || specs[1].Title() != "show_exits" {
		t.Errorf("%+v", specs)
	}
	if s, err := ParseSettings(nil); s != nil || err != nil {
		t.Error("no settings")
	}
	for _, bad := range []string{
		`{"key": "a"}`,
		`[{"key": "1a", "type": "int"}]`,
		`[{"key": "a", "type": "int"}, {"key": "A", "type": "bool"}]`,
		`[{"key": "a", "type": "list"}]`,
		`[{"key": "a", "type": "int", "default": "x"}]`,
		`[{"key": "a", "type": "int", "default": 1.5}]`,
		`[{"key": "a", "type": "int", "min": 3, "max": 1}]`,
		`[{"key": "a", "type": "int", "default": 10, "max": 9}]`,
		`[{"key": "a", "type": "choice"}]`,
		`[{"key": "a", "type": "choice", "choices": ["x", "X"]}]`,
		`[{"key": "a", "type": "choice", "choices": ["x"], "default": "y"}]`,
		`[{"key": "a", "type": "string", "choices": ["x"]}]`,
		`[{"key": "a", "type": "string", "min": 1}]`,
		`[{"key": "a", "type": "colour", "default": "red"}]`,
		`[{"key": "a", "type": "bool", "default": 1}]`,
	} {
		if _, err := ParseSettings(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	many := make([]SettingSpec, MaxSettings+1)
	for i := range many {
		many[i] = SettingSpec{Key: "k" + strings.Repeat("x", i), Type: "bool"}
	}
	if err := CheckSettings(many); err == nil {
		t.Error("too many settings accepted")
	}
}

func TestSettingValues(t *testing.T) {
	one, nine := 1.0, 9.0
	n := SettingSpec{Key: "n", Type: SettingInt, Min: &one, Max: &nine}
	for in, want := range map[string]any{"3": int64(3), " 9 ": int64(9)} {
		if v, err := n.Parse(in); err != nil || v != want {
			t.Errorf("int %q: %v %v", in, v, err)
		}
	}
	for _, in := range []string{"0", "10", "2.5", "x", "NaN", "Inf"} {
		if _, err := n.Parse(in); !errors.Is(err, ErrSettingValue) {
			t.Errorf("int %q accepted", in)
		}
	}
	if v, err := n.Coerce(4.0); err != nil || v != int64(4) {
		t.Errorf("coerce: %v %v", v, err)
	}
	if v, err := n.Coerce("5"); err != nil || v != int64(5) {
		t.Errorf("coerce text: %v %v", v, err)
	}
	b := SettingSpec{Key: "b", Type: SettingBool}
	for in, want := range map[string]bool{"on": true, "YES": true, "1": true, "off": false, "false": false} {
		if v, err := b.Parse(in); err != nil || v != want {
			t.Errorf("bool %q: %v %v", in, v, err)
		}
	}
	if _, err := b.Coerce(1.0); err == nil {
		t.Error("bool took a number")
	}
	c := SettingSpec{Key: "c", Type: SettingChoice, Choices: []string{"Plain", "Fancy"}}
	if v, err := c.Parse("fancy"); err != nil || v != "Fancy" {
		t.Errorf("choice: %v %v", v, err)
	}
	if _, err := c.Parse("odd"); err == nil {
		t.Error("choice took odd")
	}
	col := SettingSpec{Key: "col", Type: SettingColour}
	if v, err := col.Parse("#ABC"); err != nil || v != "#aabbcc" {
		t.Errorf("colour: %v %v", v, err)
	}
	for _, in := range []string{"abc", "#abcd", "#gggggg"} {
		if _, err := col.Parse(in); err == nil {
			t.Errorf("colour %q accepted", in)
		}
	}
	s := SettingSpec{Key: "s", Type: SettingString}
	if v, err := s.Coerce(2.5); err != nil || v != "2.5" {
		t.Errorf("string from number: %v %v", v, err)
	}
	if _, err := s.Parse(strings.Repeat("x", MaxSettingString+1)); err == nil {
		t.Error("long string accepted")
	}
	if Format(true) != "on" || Format(int64(3)) != "3" || Format(1.5) != "1.5" || Format("x") != "x" {
		t.Error("Format")
	}
}

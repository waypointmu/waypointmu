// SPDX-License-Identifier: GPL-3.0-or-later

package world

import (
	"errors"
	"testing"
)

func TestScriptSettingsPolicy(t *testing.T) {
	for _, n := range []string{"scriptvar_x", "scriptvar_mudlet_enableGMCP", "kecho"} {
		if err := CheckScriptWrite(n, "a b #c"); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, n := range []string{"via", "lua_mode", "mudlet_push", "script_memory", "lua_max_instructions", "commands_world", "scriptvar_", "scriptvar_a.b"} {
		if err := CheckScriptWrite(n, "1"); err == nil {
			t.Errorf("%s: a script may change it", n)
		}
	}
	if err := CheckScriptWrite("via", "x"); !errors.Is(err, ErrScriptDenied) {
		t.Errorf("via: %v", err)
	}
	for _, v := range []string{"a%;/sh x", "$(x)", `a\b`, "a\nb", "a\x00", string(make([]byte, MaxScriptValue+1))} {
		if err := CheckScriptValue(v); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
	// a stored value round-trips through the worldsets file
	b := NewBook(Options{})
	if err := b.Set("w", "scriptvar_fonts", `Bitstream Vera "Sans"`); err != nil {
		t.Fatal(err)
	}
	a, err := ParseWorldset(b.Line("w")[len("/worldset "):])
	if err != nil || len(a.Pairs) != 1 || a.Pairs[0][1] != `Bitstream Vera "Sans"` {
		t.Fatalf("%v %v", a, err)
	}
}

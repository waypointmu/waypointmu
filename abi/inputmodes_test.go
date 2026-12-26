// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "testing"

func TestParseInputModes(t *testing.T) {
	mode := func(id, label, prefix string) any {
		return []any{map[string]any{"id": id, "label": label, "prefix": prefix}}
	}
	for _, ok := range []any{mode("say", "SAY", "say "), mode("tell", "TELL", "tell {name} "), []any{}, map[string]any{}, nil} {
		if _, err := ParseInputModes(ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range []any{
		mode("cmd", "X", "x "), mode("say", "CMD", "say "), mode("say", "SAY", ""), mode("say", "SAY", "say\n"),
		mode("say", "SAY", "quit;say "), mode("say", "SAY", "say %{x} "), mode("say", "SAY", "a prefix that is much too long to be read "),
		mode("say", "SAY", "tell {who} "), "say",
	} {
		if _, err := ParseInputModes(bad); err == nil {
			t.Errorf("%v: accepted", bad)
		}
	}
}

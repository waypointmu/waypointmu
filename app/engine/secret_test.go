// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "testing"

func TestGameDeclaresSecretCommands(t *testing.T) {
	e := &Engine{}
	e.gameSecrets("w", `{"commands":["auth","auth"]}`)
	e.gameSecrets("w", `not json`)
	if len(e.secretWords["w"]) != 1 {
		t.Fatal(e.secretWords)
	}
}

// What is in the input box is not readable while it is a login command, or while the game hides the typing.
func TestSecretTypingIsNotReadable(t *testing.T) {
	e, _ := newEngine(t)
	box := engineInput{e}
	for text, want := range map[string]string{"look": "look", "connect Bob hunter2": "", "@password old=new": ""} {
		var got string
		_ = e.Do(func() { e.inputOf("w").text = text; got = box.InputText("w") })
		if got != want {
			t.Errorf("%q: %q", text, got)
		}
	}
	var got string
	_ = e.Do(func() { e.inputOf("w").text = "swordfish"; e.in.SetLocalEcho("w", false); got = box.InputText("w") })
	if got != "" {
		t.Error("hidden typing read:", got)
	}
}

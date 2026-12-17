// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wpmu.input reads what the window reported and sets the window's input box; wpmu.settings keeps
// a script's own values in worldsets-client.tf and refuses the player's settings.
func TestScriptInputAndSettings(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("test_game|game|Welcome to the test game.") })
	e.InputText("test_game", "look")
	e.Exec("test_game", `/lua wpmu.settings.set("scriptvar_seen", wpmu.input.get()); wpmu.input.set("say hi"); wpmu.input.select()`)
	e.Exec("test_game", `/lua if not wpmu.settings.set("via", "x") then wpmu.settings.set("scriptvar_refused", "yes") end`)
	eventually(t, r, "input-set", func() bool { return len(r.named("input-set")) >= 2 })
	last := r.named("input-set")[1].(map[string]any)
	if last["session"] != "test_game" || last["text"] != "say hi" || last["select"] != true {
		t.Fatalf("input-set %v", last)
	}
	b, err := os.ReadFile(filepath.Join(e.data, scriptSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); !strings.Contains(s, "scriptvar_seen=look") || !strings.Contains(s, "scriptvar_refused=yes") || strings.Contains(s, "via=") {
		t.Fatalf("settings file:\n%s", s)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package statetree

import "testing"

type withToken struct {
	Name  string `json:"name"`
	Token string `json:"token"`
}

func TestRedactHidesSecretNames(t *testing.T) {
	got := Redact(map[string]any{
		"name": "x", "apiKey": "k", "api_key": "k", "password": "p", "authHeader": "a", "keys": []any{"w"}, "keyboard": "us", "hotkey": "F1", "worldKey": "w@x", "privateKey": "pk",
		"nested": map[string]any{"bearerToken": "b", "list": []any{withToken{"n", "t"}}}, "empty": map[string]any{"token": ""},
	}, 0).(map[string]any)
	for _, k := range []string{"apiKey", "api_key", "password", "authHeader"} {
		if got[k] != Hidden {
			t.Errorf("%s = %v", k, got[k])
		}
	}
	if got["privateKey"] != Hidden || got["worldKey"] != "w@x" || got["hotkey"] != "F1" {
		t.Error("key names", got)
	}
	if got["name"] != "x" || got["keyboard"] != "us" {
		t.Error("an ordinary name was hidden", got)
	}
	if got["nested"].(map[string]any)["bearerToken"] != Hidden {
		t.Error("nested token")
	}
	if l := got["nested"].(map[string]any)["list"].([]any)[0].(map[string]any); l["token"] != Hidden || l["name"] != "n" {
		t.Error("a struct in a list", l)
	}
	if got["empty"].(map[string]any)["token"] != "" {
		t.Error("an empty secret is not 'redacted'")
	}
}

func TestRedactCutsLongText(t *testing.T) {
	got := Redact(map[string]any{"t": "abcdefghij"}, 4).(map[string]any)["t"].(string)
	if got != "abcd…" {
		t.Fatal(got)
	}
}

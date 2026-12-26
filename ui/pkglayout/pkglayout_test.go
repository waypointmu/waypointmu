// SPDX-License-Identifier: GPL-3.0-or-later

package pkglayout

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// With TabsFree, bringing another tab to the front does not make the arrangement the player's;
// moving a panel does.
func TestTabsFree(t *testing.T) {
	const layout = `{"widgets":{"root":{"kind":"split","dir":"row","sizes":[0.3,0.7],"kids":[
		{"kind":"region","id":"left","tabs":["win:a","win:b"],"active":"win:a"},{"kind":"text"}]}}}`
	var kept string
	dir := t.TempDir()
	h := Host{
		RecordPath: func(string) string { return filepath.Join(dir, "w.pkg") },
		Widgets:    func(string) string { return kept },
		Write:      func(_ string, raw json.RawMessage) error { kept = string(raw); return nil },
		Owns:       func(string, string) bool { return true },
		Enabled:    func(string, string) bool { return false },
		TabsFree:   true,
	}
	apply := func() bool {
		ok, err := h.Default("w", "pkg:p", []byte(layout))
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !apply() || kept == "" {
		t.Fatal("not applied")
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(kept), &m)
	m["root"].(map[string]any)["kids"].([]any)[0].(map[string]any)["active"] = "win:b"
	b, _ := json.Marshal(m)
	kept = string(b)
	if !apply() {
		t.Fatal("a tab choice counted as arranging")
	}
	// the package gone: the world has what it had before
	h.Check("w")
	if kept != "" || h.Load("w") != nil {
		t.Fatal("not restored:", kept)
	}
	apply()
	kept = `{"root":{"kind":"text"}}`
	if apply() {
		t.Fatal("the player's arrangement was replaced")
	}
	h.Check("w")
	if kept != `{"root":{"kind":"text"}}` {
		t.Fatal("the player's arrangement was undone:", kept)
	}
}

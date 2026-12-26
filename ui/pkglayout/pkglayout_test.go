// SPDX-License-Identifier: GPL-3.0-or-later

package pkglayout

import (
	"encoding/json"
	"path/filepath"
	"strings"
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

// A package's newer default replaces its own older one after a tab choice and a window the client
// placed by itself; a panel the player moved is still theirs, and they are told once.
func TestNewerDefault(t *testing.T) {
	const old = `{"widgets":{"root":{"kind":"split","dir":"row","sizes":[0.3,0.7],"kids":[{"kind":"region","id":"l","tabs":["win:a","win:b"],"active":"win:a"},{"kind":"text"}]}}}`
	const newer = `{"widgets":{"root":{"kind":"split","dir":"row","sizes":[0.3,0.7],"kids":[{"kind":"region","id":"l","tabs":["win:a","win:b","win:map"],"active":"win:a"},{"kind":"text"}]}}}`
	var kept string
	told := 0
	dir := t.TempDir()
	h := Host{
		RecordPath: func(string) string { return filepath.Join(dir, "w.pkg") },
		Widgets:    func(string) string { return kept },
		Write:      func(_ string, raw json.RawMessage) error { kept = string(raw); return nil },
		Owns:       func(string, string) bool { return true },
		Enabled:    func(string, string) bool { return true },
		Kept:       func(string, string) { told++ },
		TabsFree:   true,
	}
	apply := func(l string) bool {
		ok, err := h.Default("w", "pkg:p", []byte(l))
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	apply(old)
	kept = strings.Replace(kept, `["win:a","win:b"]`, `["win:a","win:b","win:own"]`, 1)
	if !apply(newer) || !strings.Contains(kept, "win:map") {
		t.Fatal("the newer default was not applied:", kept)
	}
	kept = strings.Replace(kept, `"win:a",`, ``, 1)
	if apply(newer) || apply(old) || told != 1 {
		t.Fatal("a moved panel:", told, kept)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/app/config"
)

// A world file's ";;; -x" line (charset, link, -o options) stays with its world when the phone saves
// worlds, a relay-held world's too, over restarts.
func TestWorldExtrasSurviveSaving(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	data := t.TempDir()
	k := &keychain{m: map[string]string{}}
	start := func() *Bridge {
		b, err := Start(data, "test", k, &heard{})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	save := func(b *Bridge, w map[string]any) map[string]any {
		var out map[string]any
		if err := json.Unmarshal(call(t, b, "saveWorld", w), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	b := start()
	worlds := []map[string]any{
		save(b, map[string]any{"name": "Lantern", "host": "mush.invalid", "port": 4201}),
		save(b, map[string]any{"name": "Held", "host": "held.invalid", "port": 4000, "relayWorld": "abc123"}),
	}
	b.Close()

	var file string
	_ = filepath.WalkDir(data, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == config.WorldFileName {
			file = p
		}
		return nil
	})
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const extras = `;;; -x{"charset":"latin1","link":"https://example.invalid/","opts":{"mccp":"off"}}`
	var lines []string
	for _, l := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(l, "/test addworld(") {
			lines = append(lines, extras)
		}
		lines = append(lines, l)
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, round := range []string{"first", "second"} {
		b = start()
		for i := range worlds {
			worlds[i] = save(b, worlds[i])
		}
		b.Close()
		text, err = os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// the parser writes the three in its own order
		n := 0
		for _, l := range strings.Split(string(text), "\n") {
			if strings.HasPrefix(l, ";;; -x") && strings.Contains(l, `"charset":"latin1"`) &&
				strings.Contains(l, `"link":"https://example.invalid/"`) && strings.Contains(l, `"opts":{"mccp":"off"}`) {
				n++
			}
		}
		if n != 2 {
			t.Fatalf("%s save: %d of 2 lines left:\n%s", round, n, text)
		}
	}
	if worlds[1]["relayWorld"] != "abc123" {
		t.Errorf("the relay-held world: %v", worlds[1])
	}
}

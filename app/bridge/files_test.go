// SPDX-License-Identifier: GPL-3.0-or-later

package bridge

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileAreaAndLibraryMethods(t *testing.T) {
	d := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("HOME", d)
	t.Setenv("WPMU_HOME", d)
	wd := t.TempDir()
	t.Chdir(wd)
	b, err := StartWith(Options{DataDir: filepath.Join(d, "system"), UserDir: filepath.Join(d, "user"), Version: "1.0.0"},
		&keychain{m: map[string]string{}}, &heard{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	call(t, b, "saveWorld", map[string]any{"name": "Trek", "host": "example.org", "port": 4201})
	if got := string(call(t, b, "filesList", map[string]any{"path": "config"})); !strings.Contains(got, "worlds.tf") {
		t.Fatal(got)
	}
	if ok, _ := json.Marshal(call(t, b, "syncSwap", map[string]any{"path": "a.txt", "expect": "", "data": "aGk="})); string(ok) != "true" {
		t.Fatal(string(ok))
	}
	if got := string(call(t, b, "filesRead", map[string]any{"path": "home/a.txt"})); !strings.Contains(got, `"hi"`) {
		t.Fatal(got)
	}
	var out struct{ File string }
	json.Unmarshal(call(t, b, "filesExport", map[string]any{}), &out)
	if out.File == "" {
		t.Fatal("nothing exported")
	}
	call(t, b, "filesImportCheck", map[string]any{"path": out.File})
	call(t, b, "library", map[string]any{})
}

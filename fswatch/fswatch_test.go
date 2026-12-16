// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A watched file reports a change when it is written, appears or goes; a name outside the folder
// is refused.
func TestWatchReportsChanges(t *testing.T) {
	dir := t.TempDir()
	stat := DirStat(dir)
	w, err := New(stat, "data.txt")
	if err != nil {
		t.Fatal(err)
	}
	if w.Changed() {
		t.Fatal("a file that is missing and still missing changed")
	}
	path := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !w.Changed() {
		t.Fatal("a file that appeared did not change")
	}
	if w.Changed() {
		t.Fatal("the same file changed twice")
	}
	later := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(path, []byte("three"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if !w.Changed() {
		t.Fatal("a rewritten file did not change")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !w.Changed() {
		t.Fatal("a removed file did not change")
	}
	for _, bad := range []string{"", "../x", "/etc/passwd", "a\\b", "a/../../b"} {
		if _, err := New(stat, bad); err == nil {
			t.Fatalf("watched %q", bad)
		}
	}
}

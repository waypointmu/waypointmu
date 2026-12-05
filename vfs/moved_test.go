// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"os"
	"path/filepath"
	"testing"
)

// A Dir whose folder was renamed keeps working once told where it went.
func TestDirMoved(t *testing.T) {
	base := t.TempDir()
	from, to := filepath.Join(base, "old"), filepath.Join(base, "new")
	d, err := NewDir(from, Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.WriteFile("a.txt", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	if err := d.Moved(to); err != nil {
		t.Fatal(err)
	}
	if b, err := d.ReadFile("a.txt"); err != nil || string(b) != "x" {
		t.Fatalf("read after move: %q %v", b, err)
	}
	if p, _ := d.Real("b.txt"); filepath.Dir(p) != func() string { r, _ := filepath.EvalSymlinks(to); return r }() {
		t.Fatalf("real path %s", p)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package tflib

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryAndExtract(t *testing.T) {
	for _, n := range []string{"stdlib.tf", "tf-help"} {
		if _, err := fs.Stat(FS, n); err != nil {
			t.Fatalf("%s missing: %v", n, err)
		}
	}
	names, _ := fs.Glob(FS, "*")
	if len(names) != 53 {
		t.Fatalf("library has %d files, want 53", len(names))
	}
	d, err := Extract(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := fs.ReadFile(FS, "stdlib.tf")
	got, err := os.ReadFile(filepath.Join(d, "stdlib.tf"))
	if err != nil || string(got) != string(want) {
		t.Fatalf("extracted stdlib.tf differs: %v", err)
	}
	if len(Version()) != 12 {
		t.Fatalf("Version() = %q", Version())
	}
}

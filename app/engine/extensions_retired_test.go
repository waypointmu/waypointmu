package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/pkg"
)

func TestExtensionListSkipsLibrariesAndRetired(t *testing.T) {
	data := t.TempDir()
	mk := func(id, ver string, manifest bool) pkg.LockEntry {
		d := filepath.Join(data, "lib", id, ver)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, id+".js"), []byte("//"), 0o644); err != nil {
			t.Fatal(err)
		}
		if manifest {
			if err := os.WriteFile(filepath.Join(d, "extension.json"), []byte(`{"id":"`+id+`","version":"`+ver+`"}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return pkg.LockEntry{Version: ver, Dir: d}
	}
	lock := pkg.LockFile{Schema: 1, Libs: map[string]pkg.LockEntry{
		"wpmu-ui":  mk("wpmu-ui", "0.1.0", true),   // retired, even with a manifest
		"cairn-js": mk("cairn-js", "0.9.6", false), // a library with a .js file: not an extension
		"real-ext": mk("real-ext", "1.0.0", true),  // an extension
	}}
	e := &Engine{data: data}
	got := e.extensionList(lock)
	if !slices.Contains(got, "real-ext") || slices.Contains(got, "wpmu-ui") || slices.Contains(got, "cairn-js") {
		t.Fatalf("extensionList = %v", got)
	}
}

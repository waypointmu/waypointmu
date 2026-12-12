package pkg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRetireRemovesFolderAndLockEntry(t *testing.T) {
	home := t.TempDir()
	l := &Libs{Home: home}
	dir := filepath.Join(home, "lib", "old-lib", "0.1.0")
	keep := filepath.Join(home, "lib", "keep", "1.0.0")
	for _, d := range []string{dir, keep} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.saveLock(LockFile{Schema: 1, Libs: map[string]LockEntry{"old-lib": {Version: "0.1.0", Dir: dir}, "keep": {Version: "1.0.0", Dir: keep}}}); err != nil {
		t.Fatal(err)
	}
	gone, err := l.Retire("old-lib", "absent", "../escape", "")
	if err != nil || len(gone) != 1 || gone[0] != "old-lib" {
		t.Fatalf("Retire = %v, %v", gone, err)
	}
	if _, err := os.Stat(filepath.Join(home, "pkgs", "old-lib")); !os.IsNotExist(err) {
		t.Fatal("folder still there")
	}
	lf, _ := l.readLock()
	if _, ok := lf.Libs["old-lib"]; ok || lf.Libs["keep"].Version != "1.0.0" {
		t.Fatalf("lock = %+v", lf.Libs)
	}
	if _, err := os.Stat(filepath.Join(home, "pkgs", "keep", "1.0.0")); err != nil {
		t.Fatal("another library was touched")
	}
	if gone, _ := l.Retire("old-lib"); len(gone) != 0 {
		t.Fatalf("second run removed %v", gone)
	}
}

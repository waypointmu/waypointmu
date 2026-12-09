package pkg

import (
	"os"
	"path/filepath"
	"testing"
)

// Libraries installed in <Home>/libs move to <Home>/lib, and libs.lock follows; files beside the
// versions of a folder already in lib/ (wpmu's own scripts) are left alone.
func TestLibrariesMoveToLib(t *testing.T) {
	home := t.TempDir()
	old := filepath.Join(home, "libs", "tf-lib", "5.0.8")
	own := filepath.Join(home, "lib", "wpmu", "wpmu")
	for _, d := range []string{old, own} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(old, "local.tf"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := &Libs{Home: home}
	if err := l.saveLock(LockFile{Schema: 1, Libs: map[string]LockEntry{"tf-lib": {Version: "5.0.8", Dir: old}}}); err != nil {
		t.Fatal(err)
	}
	lf, err := l.Lock()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "lib", "tf-lib", "5.0.8")
	if got := lf.Libs["tf-lib"].Dir; got != want {
		t.Fatalf("lock names %s, want %s", got, want)
	}
	if b, err := os.ReadFile(filepath.Join(want, "local.tf")); err != nil || string(b) != "mine" {
		t.Fatalf("the player's file: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, "libs")); !os.IsNotExist(err) {
		t.Fatalf("libs/ is still there: %v", err)
	}
	if _, err := os.Stat(own); err != nil {
		t.Fatal(err)
	}
}

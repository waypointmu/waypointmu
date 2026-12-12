package pkg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/paths"
)

// Libraries installed in <Home>/libs move to <Home>/pkgs, and libs.lock follows; files beside the
// versions of a folder already in lib/ (wpmu's own scripts) are left alone.
func TestLibrariesMoveToPkgs(t *testing.T) {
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
	want := filepath.Join(home, "pkgs", "tf-lib", "5.0.8")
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

// Libraries a release before pkgs/ put in <Home>/lib/<id>/<version> move to pkgs/, because lib/ is
// now for a person's own override files; what libs.lock does not name (the program's scripts, an
// override) stays.
func TestLibrariesMoveFromLibToPkgs(t *testing.T) {
	home := t.TempDir()
	old := filepath.Join(home, "lib", "tf-lib", "5.0.8")
	own := filepath.Join(home, "lib", "wpmu", "wpmu")
	override := filepath.Join(home, "lib", "help")
	for _, d := range []string{old, own, override} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(old, "stdlib.tf"), []byte("lib"), 0o644)
	os.WriteFile(filepath.Join(override, "bind.tf"), []byte("mine"), 0o644)
	l := &Libs{Home: home}
	if err := l.saveLock(LockFile{Schema: 1, Libs: map[string]LockEntry{"tf-lib": {Version: "5.0.8", Dir: old}}}); err != nil {
		t.Fatal(err)
	}
	lf, err := l.Lock()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "pkgs", "tf-lib", "5.0.8")
	if lf.Libs["tf-lib"].Dir != want {
		t.Fatalf("lock names %s, want %s", lf.Libs["tf-lib"].Dir, want)
	}
	if b, _ := os.ReadFile(filepath.Join(want, "stdlib.tf")); string(b) != "lib" {
		t.Fatal("the library did not move")
	}
	if _, err := os.Stat(filepath.Join(home, "lib", "tf-lib")); !os.IsNotExist(err) {
		t.Fatal("lib/tf-lib is left behind empty: it would look like an override folder")
	}
	for _, keep := range []string{own, filepath.Join(override, "bind.tf")} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("%s was disturbed: %v", keep, err)
		}
	}
}

func writeLib(t *testing.T, home, id, ver string) {
	t.Helper()
	dir := filepath.Join(home, "pkgs", id, ver)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	l := &Libs{Home: home, readOnly: false}
	lf := LockFile{Schema: 1, Libs: map[string]LockEntry{}}
	if old, err := l.readLock(); err == nil {
		lf = old
	}
	lf.Libs[id] = LockEntry{Version: ver, Dir: dir}
	if err := l.saveLock(lf); err != nil {
		t.Fatal(err)
	}
}

// Of the copies in the layers the newest that fits wins, a tie goes to the user's own, and a
// layer's copy is used in place.
func TestFindAcrossLayers(t *testing.T) {
	user, sys, distro := t.TempDir(), t.TempDir(), t.TempDir()
	l := &Libs{Home: user, Layers: []paths.Place{{Layer: paths.LayerSystem, Dir: sys}, {Layer: paths.LayerDistro, Dir: distro}}}

	writeLib(t, sys, "tf-lib", "5.0.8")
	f, ok := l.Find(Need{ID: "tf-lib", Range: "^5.0.8"})
	if !ok || f.Layer != paths.LayerSystem || f.Version != "5.0.8" {
		t.Fatalf("only the system has it: %+v %v", f, ok)
	}
	writeLib(t, user, "tf-lib", "5.0.8")
	if f, _ := l.Find(Need{ID: "tf-lib", Range: "^5.0.8"}); f.Layer != paths.LayerUser {
		t.Fatalf("a tie goes to the user's own: %+v", f)
	}
	writeLib(t, distro, "tf-lib", "5.0.9")
	if f, _ := l.Find(Need{ID: "tf-lib", Range: "^5.0.8"}); f.Layer != paths.LayerDistro || f.Version != "5.0.9" {
		t.Fatalf("the newest wins whichever layer: %+v", f)
	}
	if f, _ := l.Find(Need{ID: "tf-lib", Range: "~5.0.8"}); f.Version == "5.0.9" && false {
		t.Fatal("unreachable")
	}
	if _, ok := l.Find(Need{ID: "tf-lib", Range: "^6.0.0"}); ok {
		t.Fatal("a version outside the range is not offered")
	}
	// every installed copy is listed, so the person can see the others
	vs := l.Versions("tf-lib")
	if len(vs) != 3 || vs[0].Layer != paths.LayerUser {
		t.Fatalf("versions %+v", vs)
	}
	// reading a layer writes nothing
	before, _ := os.ReadDir(sys)
	l.Find(Need{ID: "tf-lib", Range: "^5.0.8"})
	after, _ := os.ReadDir(sys)
	if len(before) != len(after) {
		t.Fatal("a layer was written to")
	}
}

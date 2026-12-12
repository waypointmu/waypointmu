package pkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/paths"
)

func put(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSearchDirsOrder(t *testing.T) {
	l := &Libs{Home: "/u/.wpmu", Layers: []paths.Place{{Layer: paths.LayerSystem, Dir: "/usr/local/share/waypointmu"}, {Layer: paths.LayerDistro, Dir: "/usr/share/waypointmu"}}}
	sysPkg := Found{Dir: "/usr/local/share/waypointmu/pkgs/tf-lib/5.0.8", Layer: paths.LayerSystem}
	got := l.SearchDirs("tf-lib", sysPkg)
	want := []string{"/u/.wpmu/lib/tf-lib", sysPkg.Dir, "/usr/local/share/waypointmu/lib/tf-lib"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("system package\n got %v\nwant %v", got, want)
	}
	userPkg := Found{Dir: "/u/.wpmu/pkgs/tf-lib/5.0.9", Layer: paths.LayerUser}
	if got := l.SearchDirs("tf-lib", userPkg); len(got) != 2 {
		t.Errorf("the administrator's patch must not apply to the user's own package: %v", got)
	}
}

func TestOverrideLifecycle(t *testing.T) {
	home, share := t.TempDir(), t.TempDir()
	l := &Libs{Home: home, Layers: []paths.Place{{Layer: paths.LayerSystem, Dir: share}}}
	pkgDir := filepath.Join(share, "pkgs", "tf-lib", "5.0.8")
	put(t, filepath.Join(pkgDir, "bind.tf"), "/bind installed\n")
	put(t, filepath.Join(pkgDir, "other.tf"), "other\n")
	f := Found{ID: "tf-lib", Version: "5.0.8", Dir: pkgDir, Layer: paths.LayerSystem}

	// /override copies the installed file and records what it was made against
	dst, err := l.Override("tf-lib", "bind.tf", f)
	if err != nil || dst != filepath.Join(home, "lib", "tf-lib", "bind.tf") {
		t.Fatalf("Override = %q, %v", dst, err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "/bind installed\n" {
		t.Fatalf("copy: %q", b)
	}
	if _, err := l.Override("tf-lib", "bind.tf", f); err != ErrOverrideExist {
		t.Fatalf("second override: %v", err)
	}
	if _, err := l.Override("tf-lib", "nope.tf", f); err != ErrNotInLibrary {
		t.Fatalf("missing file: %v", err)
	}
	if _, err := l.Override("tf-lib", "../x", f); err == nil {
		t.Fatal("a path out of the library must be refused")
	}

	sh := l.Shadowed("tf-lib", f)
	if len(sh) != 1 || sh[0].File != "bind.tf" || sh[0].Changed || sh[0].Base != "5.0.8" || sh[0].Shadows != filepath.Join(pkgDir, "bind.tf") {
		t.Fatalf("shadowed %+v", sh)
	}

	// a library update changes the file the override was made for: it is flagged, with a note
	put(t, filepath.Join(pkgDir, "bind.tf"), "/bind new\n")
	f.Version = "5.0.9"
	sh = l.Shadowed("tf-lib", f)
	if len(sh) != 1 || !sh[0].Changed {
		t.Fatalf("the change was not noticed: %+v", sh)
	}
	notes := ShadowNotes(sh, "5.0.9")
	if len(notes) != 1 || !strings.Contains(notes[0], "bind.tf") || !strings.Contains(notes[0], "5.0.8") {
		t.Fatalf("notes %v", notes)
	}
}

// An override made by hand is recorded when first seen, so a later change is noticed too.
func TestHandMadeOverrideIsTrackedFromFirstSight(t *testing.T) {
	home := t.TempDir()
	l := &Libs{Home: home}
	pkgDir := filepath.Join(home, "pkgs", "tf-lib", "5.0.8")
	put(t, filepath.Join(pkgDir, "stdlib.tf"), "v1\n")
	put(t, filepath.Join(home, "lib", "tf-lib", "stdlib.tf"), "mine\n")
	put(t, filepath.Join(home, "lib", "tf-lib", "extra.tf"), "new file\n") // adds a file the library lacks
	f := Found{ID: "tf-lib", Version: "5.0.8", Dir: pkgDir, Layer: paths.LayerUser}

	sh := l.Shadowed("tf-lib", f)
	if len(sh) != 2 {
		t.Fatalf("%+v", sh)
	}
	for _, s := range sh {
		if s.Changed {
			t.Fatalf("nothing has changed yet: %+v", s)
		}
		if s.File == "extra.tf" && s.Shadows != "" {
			t.Fatalf("extra.tf shadows nothing: %+v", s)
		}
	}
	put(t, filepath.Join(pkgDir, "stdlib.tf"), "v2\n")
	changed := 0
	for _, s := range l.Shadowed("tf-lib", f) {
		if s.Changed {
			changed++
		}
	}
	if changed != 1 {
		t.Fatalf("exactly the shadowing override is out of date, got %d", changed)
	}
}

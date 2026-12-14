//go:build js && wasm

package nodefs

// The whole path: Go's os package, through globalThis.fs, onto a vfs. Run with
//   GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./vfs/nodefs

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/vfs"
)

func TestTheOSPackageOverAVFS(t *testing.T) {
	mem := vfs.NewMem(vfs.Options{})
	Install(mem, "/home")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(os.MkdirAll("/data/pkg/a/b", 0o700))
	must(os.WriteFile("/data/pkg/a/b/f.txt", []byte("hello"), 0o600))
	got, err := os.ReadFile("/data/pkg/a/b/f.txt")
	must(err)
	if string(got) != "hello" {
		t.Fatalf("read %q", got)
	}
	if b, err := mem.ReadFile("data/pkg/a/b/f.txt"); err != nil || string(b) != "hello" {
		t.Fatalf("not on the vfs: %q %v", b, err)
	}

	f, err := os.OpenFile("/data/pkg/a/b/f.txt", os.O_WRONLY|os.O_APPEND, 0)
	must(err)
	_, err = f.WriteString(" world")
	must(err)
	must(f.Close())
	f, err = os.Open("/data/pkg/a/b/f.txt")
	must(err)
	_, err = f.Seek(6, io.SeekStart)
	must(err)
	rest, err := io.ReadAll(f)
	must(err)
	must(f.Close())
	if string(rest) != "world" {
		t.Fatalf("after append %q", rest)
	}

	if _, err := os.OpenFile("/data/pkg/a/b/f.txt", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("excl: %v", err)
	}
	if _, err := os.Stat("/data/none"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}

	// a folder moves as a whole, and the old one is gone
	must(os.Rename("/data/pkg", "/data/moved"))
	var seen []string
	must(filepath.WalkDir("/data", func(p string, _ fs.DirEntry, err error) error {
		seen = append(seen, p)
		return err
	}))
	want := []string{"/data", "/data/moved", "/data/moved/a", "/data/moved/a/b", "/data/moved/a/b/f.txt"}
	if len(seen) != len(want) {
		t.Fatalf("walk %v", seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("walk %v", seen)
		}
	}

	// temporary files, as installers use them
	tmp, err := os.MkdirTemp("/data", "stage-*")
	must(err)
	tf, err := os.CreateTemp(tmp, "x-*")
	must(err)
	_, err = tf.Write([]byte("t"))
	must(err)
	must(tf.Sync())
	must(tf.Close())
	must(os.Rename(tf.Name(), "/data/moved/kept"))
	must(os.RemoveAll(tmp))
	a, err := os.Stat("/data/moved/kept")
	must(err)
	b, err := os.Lstat("/data/moved/kept")
	must(err)
	if !os.SameFile(a, b) || a.Size() != 1 || a.ModTime().IsZero() {
		t.Fatalf("stat: same %v size %d time %v", os.SameFile(a, b), a.Size(), a.ModTime())
	}

	// relative names resolve against the working folder
	must(os.MkdirAll("/home", 0o700))
	must(os.WriteFile("rel.txt", []byte("r"), 0o600))
	if _, err := mem.ReadFile("home/rel.txt"); err != nil {
		t.Fatal(err)
	}

	// a folder opened as a root, as the package manager reads what it installed
	root, err := os.OpenRoot("/data/moved")
	must(err)
	defer root.Close()
	rf, err := root.Open("a/b/f.txt")
	must(err)
	all, err := io.ReadAll(rf)
	must(err)
	must(rf.Close())
	if string(all) != "hello world" {
		t.Fatalf("through a root: %q", all)
	}
	if _, err := root.Open("../none"); err == nil {
		t.Fatal("left the root")
	}

	must(os.RemoveAll("/data"))
	if _, err := os.Stat("/data"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("still there: %v", err)
	}
}

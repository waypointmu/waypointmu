// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
)

func newDir(t *testing.T, o Options) (*Dir, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "pkg")
	o.Create = true
	d, err := NewDir(root, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, base
}

func TestReadWriteRoundTrip(t *testing.T) {
	d, _ := newDir(t, Options{})
	if err := d.Mkdir("sub"); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteFile("/sub/a.txt", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := d.Append("sub/a.txt", []byte(" world")); err != nil {
		t.Fatal(err)
	}
	b, err := d.ReadFile("sub/./a.txt")
	if err != nil || string(b) != "hello world" {
		t.Fatalf("got %q %v", b, err)
	}
	if err := d.Rename("sub/a.txt", "b.txt"); err != nil {
		t.Fatal(err)
	}
	ents, err := d.ReadDir("/")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "b.txt,sub" {
		t.Fatalf("entries %v", names)
	}
	if err := d.Remove("b.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Stat("b.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat after remove: %v", err)
	}
}

func TestEscapesRefused(t *testing.T) {
	d, base := newDir(t, Options{})
	os.WriteFile(filepath.Join(base, "secret"), []byte("x"), 0o600)
	if err := os.Symlink(filepath.Join(base, "secret"), filepath.Join(base, "pkg", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, filepath.Join(base, "pkg", "dirlink")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		op   string
		name string
	}{
		{"read", "../secret"}, {"read", "/../secret"}, {"read", "a/../../secret"},
		{"read", `..\secret`}, {"read", "C:/x"}, {"read", "a\x00b"},
		{"read", "link"}, {"read", "dirlink/secret"},
		{"write", "../escape"}, {"write", "link"}, {"write", "dirlink/new"},
		{"rename", "dirlink/new"}, {"real", "dirlink/secret"}, {"mkdir", "dirlink/d"},
	}
	for _, c := range cases {
		var err error
		switch c.op {
		case "read":
			_, err = d.ReadFile(c.name)
		case "write":
			err = d.WriteFile(c.name, []byte("x"))
		case "rename":
			d.WriteFile("f", []byte("x"))
			err = d.Rename("f", c.name)
		case "real":
			_, err = d.Real(c.name)
		case "mkdir":
			err = d.Mkdir(c.name)
		}
		if !errors.Is(err, ErrEscape) {
			t.Errorf("%s %q: want ErrEscape, got %v", c.op, c.name, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(base, "secret")); string(b) != "x" {
		t.Fatal("outside file was changed")
	}
	if _, err := os.Stat(filepath.Join(base, "new")); err == nil {
		t.Fatal("a file was created outside the folder")
	}
}

func TestSymlinkInsideAllowed(t *testing.T) {
	d, base := newDir(t, Options{})
	d.WriteFile("real.txt", []byte("ok"))
	os.Symlink("real.txt", filepath.Join(base, "pkg", "alias")) // relative links inside work
	if b, err := d.ReadFile("alias"); err != nil || string(b) != "ok" {
		t.Fatalf("got %q %v", b, err)
	}
	// absolute links are refused even when they point inside (os.Root's rule)
	os.Symlink(filepath.Join(base, "pkg", "real.txt"), filepath.Join(base, "pkg", "abs"))
	if _, err := d.ReadFile("abs"); !errors.Is(err, ErrEscape) {
		t.Fatalf("absolute link: %v", err)
	}
}

// On a case-insensitive volume (macOS default) a differently cased name is the same file, and
// it must still resolve inside the folder.
func TestCaseVariantsStayInside(t *testing.T) {
	d, base := newDir(t, Options{})
	d.WriteFile("File.txt", []byte("x"))
	_, err := d.ReadFile("FILE.TXT")
	insensitive := err == nil
	if runtime.GOOS == "darwin" && !insensitive {
		t.Log("volume is case-sensitive")
	}
	p, err := d.Real("FILE.TXT")
	if err != nil {
		t.Fatal(err)
	}
	realBase, _ := filepath.EvalSymlinks(filepath.Join(base, "pkg"))
	if !within(realBase, p) {
		t.Fatalf("%s is outside %s", p, realBase)
	}
	if _, err := d.ReadFile("../PKG/File.txt"); !errors.Is(err, ErrEscape) {
		t.Fatalf("case trick with ..: %v", err)
	}
}

func TestCaps(t *testing.T) {
	d, _ := newDir(t, Options{MaxRead: 4, MaxFile: 6})
	if err := d.WriteFile("big", make([]byte, 7)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("write over MaxFile: %v", err)
	}
	if err := d.WriteFile("f", []byte("12345")); err != nil {
		t.Fatal(err)
	}
	if err := d.Append("f", []byte("67")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("append over MaxFile: %v", err)
	}
	if _, err := d.ReadFile("f"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("read over MaxRead: %v", err)
	}
}

func TestReadOnly(t *testing.T) {
	d, _ := newDir(t, Options{ReadOnly: true})
	for _, err := range []error{d.WriteFile("x", nil), d.Append("x", nil), d.Mkdir("x"), d.Remove("x"), d.Rename("x", "y")} {
		if !errors.Is(err, ErrReadOnly) {
			t.Fatalf("want ErrReadOnly, got %v", err)
		}
	}
}

func TestMux(t *testing.T) {
	own, _ := newDir(t, Options{})
	prof, _ := newDir(t, Options{})
	res, _ := newDir(t, Options{ReadOnly: true})
	m := NewMux(own)
	if err := m.Mount("/profile", prof); err != nil {
		t.Fatal(err)
	}
	m.Mount("/granted/maps", res)
	m.WriteFile("mine.txt", []byte("1"))
	m.WriteFile("/profile/shared.txt", []byte("2"))
	if b, _ := prof.ReadFile("shared.txt"); string(b) != "2" {
		t.Fatal("profile mount not routed")
	}
	if _, err := own.Stat("profile/shared.txt"); err == nil {
		t.Fatal("profile write landed in the own folder")
	}
	if err := m.WriteFile("/granted/maps/x", nil); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only mount: %v", err)
	}
	if err := m.Rename("mine.txt", "/profile/mine.txt"); !errors.Is(err, ErrCrossMount) {
		t.Fatalf("cross-mount rename: %v", err)
	}
	if _, err := m.ReadFile("/profile/../mine.txt"); !errors.Is(err, ErrEscape) {
		t.Fatalf("escape through mux: %v", err)
	}
	if err := m.Mount("../x", prof); !errors.Is(err, ErrEscape) {
		t.Fatalf("bad mount prefix: %v", err)
	}
	m2 := NewMux(nil)
	if _, err := m2.ReadFile("x"); !errors.Is(err, ErrNoMount) {
		t.Fatalf("no root: %v", err)
	}
}

func TestAsyncRunsOnWorkerAndResumesOnLoop(t *testing.T) {
	d, _ := newDir(t, Options{})
	l := core.NewLoop(core.LoopOptions{Clock: core.NewFakeClock(timeZero), Workers: core.InlineWorkers})
	a := Async{Loop: l, Src: 1, FS: d}
	var got string
	var onLoop bool
	a.WriteFile("a", []byte("hi"), func(err error) {
		if err != nil {
			t.Error(err)
		}
		a.ReadFile("a", func(b []byte, err error) { got, onLoop = string(b), l.OnLoop() })
	})
	l.RunUntilIdle()
	if got != "hi" || !onLoop {
		t.Fatalf("got %q onLoop=%v", got, onLoop)
	}
	l.Close()
}

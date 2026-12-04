// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// libCopy makes a read-only "library copy" with a few files.
func libCopy(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "lib")
	files := map[string]string{
		"config.lua":         "mpackage = 'echo'\n",
		"echo.xml":           "<MudletPackage/>\n",
		"settings.lua":       "return {color='red'}\n",
		"img/logo.png":       "PNG",
		"img/icons/a.png":    "A",
		"plugins/README.txt": "drop plugins here\n",
	}
	for n, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func newOverlay(t *testing.T, lower string) (*Overlay, string) {
	t.Helper()
	upper := filepath.Join(t.TempDir(), "data", "echo")
	o, err := NewOverlay(lower, upper, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { o.Close() })
	return o, upper
}

func names(t *testing.T, f FS, dir string) string {
	t.Helper()
	ents, err := f.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() {
			n += "/"
		}
		out = append(out, n)
	}
	return strings.Join(out, ",")
}

func read(t *testing.T, f FS, name string) string {
	t.Helper()
	b, err := f.ReadFile(name)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", name, err)
	}
	return string(b)
}

func TestOverlayReadsFallThrough(t *testing.T) {
	lib := libCopy(t)
	o, upper := newOverlay(t, lib)
	if got := read(t, o, "settings.lua"); got != "return {color='red'}\n" {
		t.Fatalf("got %q", got)
	}
	if got := names(t, o, "/"); got != "config.lua,echo.xml,img/,plugins/,settings.lua" {
		t.Fatalf("root %s", got)
	}
	if st, err := o.Stat("img/icons"); err != nil || !st.IsDir() {
		t.Fatalf("stat %v %v", st, err)
	}
	// nothing was written
	if ents, _ := os.ReadDir(upper); len(ents) != 0 {
		t.Fatalf("upper not empty: %v", ents)
	}
	// Open of a folder lists both layers
	f, err := o.Open("img")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ents, err := f.(fs.ReadDirFile).ReadDir(-1)
	if err != nil || len(ents) != 2 {
		t.Fatalf("open dir: %v %v", ents, err)
	}
}

func TestOverlayWritesGoUp(t *testing.T) {
	lib := libCopy(t)
	o, upper := newOverlay(t, lib)
	// a settings file the package rewrites
	if err := o.WriteFile("settings.lua", []byte("return {color='blue'}\n")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, o, "settings.lua"); got != "return {color='blue'}\n" {
		t.Fatalf("got %q", got)
	}
	b, _ := os.ReadFile(filepath.Join(lib, "settings.lua"))
	if string(b) != "return {color='red'}\n" {
		t.Fatalf("the library copy changed: %q", b)
	}
	// a plugin downloaded into a folder the library copy has
	if err := o.WriteFile("plugins/mapper.lua", []byte("-- plugin")); err != nil {
		t.Fatal(err)
	}
	if got := names(t, o, "plugins"); got != "README.txt,mapper.lua" {
		t.Fatalf("plugins %s", got)
	}
	// a new folder and an append to a library file (copied up first)
	if err := o.Mkdir("cache"); err != nil {
		t.Fatal(err)
	}
	if err := o.Append("cache/log.txt", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := o.Append("plugins/README.txt", []byte("more\n")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, o, "plugins/README.txt"); got != "drop plugins here\nmore\n" {
		t.Fatalf("append %q", got)
	}
	if _, err := os.Stat(filepath.Join(upper, "plugins", "README.txt")); err != nil {
		t.Fatalf("not copied up: %v", err)
	}
	// writing into a folder that does not exist fails as on a plain folder
	if err := o.WriteFile("nope/x.txt", nil); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want not exist, got %v", err)
	}
	if err := o.Mkdir("img"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("mkdir existing: %v", err)
	}
	if err := o.WriteFile("img", nil); err == nil {
		t.Fatal("wrote over a folder")
	}
	if p, err := o.Real("settings.lua"); err != nil || !strings.HasPrefix(p, o.Upper()) {
		t.Fatalf("real %q %v", p, err)
	}
	if p, err := o.Real("echo.xml"); err != nil || strings.HasPrefix(p, o.Upper()) {
		t.Fatalf("real of an unchanged file %q %v", p, err)
	}
}

func TestOverlayWhiteouts(t *testing.T) {
	lib := libCopy(t)
	o, upper := newOverlay(t, lib)
	if err := o.Remove("settings.lua"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Stat("settings.lua"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("removed file still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(upper, ".wh.settings.lua")); err != nil {
		t.Fatalf("no whiteout: %v", err)
	}
	if got := names(t, o, "."); got != "config.lua,echo.xml,img/,plugins/" {
		t.Fatalf("root %s", got)
	}
	// written again: the whiteout goes
	if err := o.WriteFile("settings.lua", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(upper, ".wh.settings.lua")); !os.IsNotExist(err) {
		t.Fatalf("whiteout left: %v", err)
	}
	// a non-empty folder cannot be removed; RemoveAll hides it, Mkdir makes it again empty
	if err := o.Remove("img"); err == nil {
		t.Fatal("removed a non-empty folder")
	}
	if err := o.RemoveAll("img"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Stat("img/logo.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("under a removed folder: %v", err)
	}
	if err := o.Mkdir("img"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, o, "img"); got != "" {
		t.Fatalf("a folder made again shows old entries: %s", got)
	}
	// an empty folder (in the view) may be removed
	if err := o.Remove("img"); err != nil {
		t.Fatal(err)
	}
	// the overlay's own names are reserved
	for _, n := range []string{".wh.x", "a/.wh..wh..opq"} {
		if err := o.WriteFile(n, nil); !errors.Is(err, ErrReserved) {
			t.Fatalf("%s: %v", n, err)
		}
		if _, err := o.Stat(n); !errors.Is(err, ErrReserved) {
			t.Fatalf("%s: %v", n, err)
		}
	}
	if _, err := o.ReadFile("../lib/settings.lua"); !errors.Is(err, ErrEscape) {
		t.Fatalf("escape: %v", err)
	}
}

func TestOverlayRename(t *testing.T) {
	lib := libCopy(t)
	o, _ := newOverlay(t, lib)
	if err := o.Rename("settings.lua", "settings.bak"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, o, "settings.bak"); got != "return {color='red'}\n" {
		t.Fatalf("got %q", got)
	}
	if _, err := o.Stat("settings.lua"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old name: %v", err)
	}
	if err := o.Rename("img", "pics"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, o, "pics"); got != "icons/,logo.png" {
		t.Fatalf("pics %s", got)
	}
	if got := read(t, o, "pics/icons/a.png"); got != "A" {
		t.Fatalf("got %q", got)
	}
	if _, err := o.Stat("img"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old folder: %v", err)
	}
	// an upper file renamed over another
	_ = o.WriteFile("a.txt", []byte("1"))
	_ = o.WriteFile("b.txt", []byte("2"))
	if err := o.Rename("a.txt", "b.txt"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, o, "b.txt"); got != "1" {
		t.Fatalf("got %q", got)
	}
}

// Two worlds over one library copy never see each other's writes, and removing a world's upper
// folder (reset) gives the package's own files back.
func TestOverlayTwoWorldsAndReset(t *testing.T) {
	lib := libCopy(t)
	a, upperA := newOverlay(t, lib)
	b, _ := newOverlay(t, lib)
	if err := a.WriteFile("settings.lua", []byte("A")); err != nil {
		t.Fatal(err)
	}
	if err := a.Remove("echo.xml"); err != nil {
		t.Fatal(err)
	}
	if err := b.WriteFile("plugins/b.lua", []byte("B")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, b, "settings.lua"); got != "return {color='red'}\n" {
		t.Fatalf("world b sees a's write: %q", got)
	}
	if _, err := b.Stat("echo.xml"); err != nil {
		t.Fatalf("world b sees a's delete: %v", err)
	}
	if _, err := a.Stat("plugins/b.lua"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("world a sees b's plugin: %v", err)
	}
	a.Close()
	if err := os.RemoveAll(upperA); err != nil {
		t.Fatal(err)
	}
	a2, err := NewOverlay(lib, upperA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Close()
	if got := read(t, a2, "settings.lua"); got != "return {color='red'}\n" {
		t.Fatalf("after reset %q", got)
	}
	if _, err := a2.Stat("echo.xml"); err != nil {
		t.Fatalf("after reset: %v", err)
	}
}

func TestOverlayRealWrite(t *testing.T) {
	lib := libCopy(t)
	o, upper := newOverlay(t, lib)
	p, err := RealForWrite(o, "settings.lua")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, o.Upper()) {
		t.Fatalf("not in the upper folder: %s", p)
	}
	if b, _ := os.ReadFile(p); string(b) != "return {color='red'}\n" {
		t.Fatalf("not copied up: %q", b)
	}
	p, err = RealForWrite(o, "img/icons/new.db")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(upper, "img", "icons", "new.db"); !strings.HasSuffix(p, filepath.Join("img", "icons", "new.db")) || filepath.Dir(p) == "" {
		t.Fatalf("got %s want %s", p, want)
	}
	if st, err := os.Stat(filepath.Dir(p)); err != nil || !st.IsDir() {
		t.Fatalf("parent not made: %v", err)
	}
}

func TestOverlayNoLower(t *testing.T) {
	o, _ := newOverlay(t, "")
	if err := o.WriteFile("x", []byte("1")); err != nil {
		t.Fatal(err)
	}
	if got := names(t, o, "."); got != "x" {
		t.Fatalf("%s", got)
	}
	if err := o.Remove("x"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, o, "."); got != "" {
		t.Fatalf("%s", got)
	}
}

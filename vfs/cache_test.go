// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package vfs

import (
	"errors"
	"io"
	"io/fs"
	"testing"
)

// counting counts the operations that reach the FS under a Cached.
type counting struct {
	FS
	n int
}

func (c *counting) ReadFile(n string) ([]byte, error)  { c.n++; return c.FS.ReadFile(n) }
func (c *counting) Stat(n string) (fs.FileInfo, error) { c.n++; return c.FS.Stat(n) }
func (c *counting) ReadDir(n string) ([]fs.DirEntry, error) {
	c.n++
	return c.FS.ReadDir(n)
}

func TestCachedReadsOnceAndSeesChanges(t *testing.T) {
	under := &counting{FS: NewMem(Options{})}
	c := NewCached(under, Options{})
	var changed []string
	c.Changed = func(n string) { changed = append(changed, n) }
	if _, err := c.Stat("a/b.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat of nothing: %v", err)
	}
	if err := c.Mkdir("a"); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteFile("a/b.txt", []byte("one")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		b, err := c.ReadFile("a/b.txt")
		if err != nil || string(b) != "one" {
			t.Fatalf("read: %q %v", b, err)
		}
		b[0] = 'X' // the caller's copy: the kept bytes stay
		if _, err := c.Stat("a/b.txt"); err != nil {
			t.Fatal(err)
		}
		if d, err := c.ReadDir("a"); err != nil || len(d) != 1 {
			t.Fatalf("list: %v %v", d, err)
		}
	}
	if under.n != 4 { // the miss, then one read, stat and listing
		t.Errorf("%d operations reached the file system, want 4", under.n)
	}
	if err := c.WriteFile("a/c.txt", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if d, _ := c.ReadDir("a"); len(d) != 2 {
		t.Errorf("a new file is not listed: %v", d)
	}
	if err := c.Append("a/b.txt", []byte("+")); err != nil {
		t.Fatal(err)
	}
	f, err := c.Open("a/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(f); string(b) != "one+" {
		t.Errorf("after an append: %q", b)
	}
	if err := c.Rename("a/b.txt", "a/d.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadFile("a/b.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old name: %v", err)
	}
	if err := c.Remove("a/d.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadFile("a/d.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a removed file: %v", err)
	}
	if len(changed) != 7 {
		t.Errorf("told of %v", changed)
	}
}

func TestCachedInvalidateShowsAnOutsideChange(t *testing.T) {
	mem := NewMem(Options{})
	c := NewCached(mem, Options{})
	if _, err := c.ReadFile("x/y"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := mem.Mkdir("x"); err != nil {
		t.Fatal(err)
	}
	if err := mem.WriteFile("x/y", []byte("there")); err != nil {
		t.Fatal(err)
	}
	c.Invalidate("x/y")
	if b, err := c.ReadFile("x/y"); err != nil || string(b) != "there" {
		t.Fatalf("%q %v", b, err)
	}
}

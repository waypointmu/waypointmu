// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package vfs

import (
	"errors"
	"io/fs"
	"testing"
)

func TestMemBasics(t *testing.T) {
	m := NewMem(Options{})

	if err := m.Mkdir("a"); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteFile("a/hello.txt", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	b, err := m.ReadFile("a/hello.txt")
	if err != nil || string(b) != "hello" {
		t.Fatalf("read: %q %v", b, err)
	}

	entries, err := m.ReadDir("a")
	if err != nil || len(entries) != 1 || entries[0].Name() != "hello.txt" || entries[0].IsDir() {
		t.Fatalf("readdir: %v %v", entries, err)
	}

	if _, err := m.Stat("a"); err != nil || !mustDir(t, m, "a") {
		t.Fatalf("stat dir: %v", err)
	}

	if err := m.Append("a/hello.txt", []byte(" world")); err != nil {
		t.Fatal(err)
	}
	if b, _ := m.ReadFile("a/hello.txt"); string(b) != "hello world" {
		t.Fatalf("append: %q", b)
	}

	if err := m.Rename("a/hello.txt", "a/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReadFile("a/hello.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old name still there: %v", err)
	}

	if err := m.Remove("a/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("a"); err != nil {
		t.Fatal(err)
	}
}

func mustDir(t *testing.T, m *Mem, name string) bool {
	t.Helper()
	st, err := m.Stat(name)
	if err != nil {
		return false
	}
	return st.IsDir()
}

func TestMemEscape(t *testing.T) {
	m := NewMem(Options{})
	if err := m.WriteFile("../x", []byte("x")); !errors.Is(err, ErrEscape) {
		t.Fatalf(".. accepted: %v", err)
	}
	if err := m.WriteFile("a\\b", []byte("x")); !errors.Is(err, ErrEscape) {
		t.Fatalf("backslash accepted: %v", err)
	}
	if err := m.WriteFile("dev/a/b", []byte("x")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing parent accepted: %v", err)
	}
}

func TestMemLimits(t *testing.T) {
	m := NewMem(Options{MaxFile: 4, MaxRead: 4})
	if err := m.WriteFile("big", []byte("12345")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("big write accepted: %v", err)
	}
	if err := m.WriteFile("ok", []byte("1234")); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteFile("ok", []byte("12345")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("big overwrite accepted: %v", err)
	}
}

func TestMemReadOnly(t *testing.T) {
	m := NewMem(Options{ReadOnly: true})
	if err := m.WriteFile("x", []byte("x")); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("write on read-only: %v", err)
	}
	if err := m.Mkdir("d"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("mkdir on read-only: %v", err)
	}
}

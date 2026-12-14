// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package vfs

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// Mem is an in-memory FS: the web build's VFS before OPFS, the backend for read-only profiles
// that keep nothing, and a handy test double. It honours the same rules as Dir (no escaping, the
// same size caps) over a tree held in memory.
type Mem struct {
	o     Options
	mu    sync.Mutex
	dirs  map[string]bool   // directory names (clean); "." is the root
	files map[string][]byte // file name -> contents
}

// NewMem returns an empty memory FS.
func NewMem(o Options) *Mem {
	if o.MaxRead <= 0 {
		o.MaxRead = DefaultMaxRead
	}
	if o.MaxFile <= 0 {
		o.MaxFile = DefaultMaxFile
	}
	return &Mem{dirs: map[string]bool{".": true}, files: map[string][]byte{}, o: o}
}

func (m *Mem) rel(name string) (string, error) { return clean(name) }

func (m *Mem) parent(name string) string {
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		return name[:i]
	}
	return "."
}

func (m *Mem) writable() error {
	if m.o.ReadOnly {
		return ErrReadOnly
	}
	return nil
}

// child returns the immediate children of dir, sorted by name.
func (m *Mem) child(dir string) []fs.DirEntry {
	prefix := dir
	if prefix != "." {
		prefix += "/"
	}
	seen := map[string]bool{}
	var out []fs.DirEntry
	add := func(name string, isDir bool) {
		if seen[name] {
			return
		}
		seen[name] = true
		out = append(out, memDirEntry{name: name, dir: isDir})
	}
	for d := range m.dirs {
		if d == "." {
			continue
		}
		if p := m.parent(d); p == dir {
			add(path.Base(d), true)
		}
	}
	for f := range m.files {
		if p := m.parent(f); p == dir {
			add(path.Base(f), false)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	_ = prefix
	return out
}

// Open returns a file's reader (or a directory handle for Stat).
func (m *Mem) Open(name string) (fs.File, error) {
	r, err := m.rel(name)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirs[r] {
		return &memFile{name: r, m: m, dir: true}, nil
	}
	b, ok := m.files[r]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return &memFile{name: r, r: bytes.NewReader(b), m: m}, nil
}

func (m *Mem) ReadFile(name string) ([]byte, error) {
	r, err := m.rel(name)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirs[r] {
		return nil, fmt.Errorf("vfs: %s is a directory", name)
	}
	b, ok := m.files[r]
	if !ok {
		return nil, fs.ErrNotExist
	}
	if int64(len(b)) > m.o.MaxRead {
		return nil, ErrTooLarge
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out, nil
}

func (m *Mem) WriteFile(name string, b []byte) error {
	if err := m.writable(); err != nil {
		return err
	}
	if int64(len(b)) > m.o.MaxFile {
		return ErrTooLarge
	}
	r, err := m.rel(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureParent(r); err != nil {
		return err
	}
	c := make([]byte, len(b))
	copy(c, b)
	m.files[r] = c
	return nil
}

func (m *Mem) Append(name string, b []byte) error {
	if err := m.writable(); err != nil {
		return err
	}
	r, err := m.rel(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureParent(r); err != nil {
		return err
	}
	if int64(len(m.files[r])+len(b)) > m.o.MaxFile {
		return ErrTooLarge
	}
	m.files[r] = append(m.files[r], b...)
	return nil
}

// ensureParent reports an error when r's parent directory does not exist (called with mu held).
func (m *Mem) ensureParent(r string) error {
	if p := m.parent(r); p != "." && !m.dirs[p] {
		return fs.ErrNotExist
	}
	return nil
}

func (m *Mem) Remove(name string) error {
	if err := m.writable(); err != nil {
		return err
	}
	r, err := m.rel(name)
	if err != nil {
		return err
	}
	if r == "." {
		return fmt.Errorf("%w: cannot remove the folder itself", ErrEscape)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirs[r] {
		if len(m.child(r)) > 0 {
			return fmt.Errorf("vfs: %s is not empty", name)
		}
		delete(m.dirs, r)
		return nil
	}
	if _, ok := m.files[r]; !ok {
		return fs.ErrNotExist
	}
	delete(m.files, r)
	return nil
}

func (m *Mem) Mkdir(name string) error {
	if err := m.writable(); err != nil {
		return err
	}
	r, err := m.rel(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r != "." && !m.dirs[m.parent(r)] {
		return fs.ErrNotExist
	}
	m.dirs[r] = true
	return nil
}

func (m *Mem) ReadDir(name string) ([]fs.DirEntry, error) {
	r, err := m.rel(name)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirs[r] {
		return nil, fs.ErrNotExist
	}
	return m.child(r), nil
}

func (m *Mem) Stat(name string) (fs.FileInfo, error) {
	r, err := m.rel(name)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirs[r] {
		return memInfo{name: r, dir: true}, nil
	}
	if b, ok := m.files[r]; ok {
		return memInfo{name: r, size: int64(len(b))}, nil
	}
	return nil, fs.ErrNotExist
}

func (m *Mem) Rename(old, newName string) error {
	if err := m.writable(); err != nil {
		return err
	}
	from, err := m.rel(old)
	if err != nil {
		return err
	}
	to, err := m.rel(newName)
	if err != nil {
		return err
	}
	if from == "." || to == "." {
		return fmt.Errorf("%w: cannot rename the folder itself", ErrEscape)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirs[from] {
		if _, ok := m.files[from]; !ok {
			return fs.ErrNotExist
		}
	}
	if err := m.ensureParent(to); err != nil {
		return err
	}
	if m.dirs[from] {
		delete(m.dirs, from)
		m.dirs[to] = true
		return nil
	}
	m.files[to] = m.files[from]
	delete(m.files, from)
	return nil
}

// Real maps a vfs name to a host path for the user's eyes only. A memory FS has no host path, so
// it returns the name itself.
func (m *Mem) Real(name string) (string, error) {
	r, err := m.rel(name)
	if err != nil {
		return "", err
	}
	return r, nil
}

type memFile struct {
	name string
	r    *bytes.Reader
	m    *Mem
	dir  bool
}

func (f *memFile) Read(p []byte) (int, error) {
	if f.r == nil {
		return 0, fs.ErrInvalid
	}
	return f.r.Read(p)
}

func (f *memFile) Seek(off int64, whence int) (int64, error) {
	if f.r == nil {
		return 0, fs.ErrInvalid
	}
	return f.r.Seek(off, whence)
}

func (f *memFile) Close() error { return nil }

func (f *memFile) Stat() (fs.FileInfo, error) {
	if f.dir {
		return memInfo{name: f.name, dir: true}, nil
	}
	return memInfo{name: f.name, size: f.r.Size()}, nil
}

type memInfo struct {
	name string
	size int64
	dir  bool
	mod  time.Time // zero where the backend keeps none
}

func (i memInfo) Name() string { return path.Base(i.name) }
func (i memInfo) Size() int64  { return i.size }
func (i memInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o700
	}
	return 0o600
}
func (i memInfo) ModTime() time.Time { return i.mod }
func (i memInfo) IsDir() bool        { return i.dir }
func (i memInfo) Sys() any           { return nil }

type memDirEntry struct {
	name string
	dir  bool
}

func (e memDirEntry) Name() string { return e.name }
func (e memDirEntry) IsDir() bool  { return e.dir }
func (e memDirEntry) Type() fs.FileMode {
	if e.dir {
		return fs.ModeDir
	}
	return 0
}
func (e memDirEntry) Info() (fs.FileInfo, error) { return memInfo{name: e.name, dir: e.dir}, nil }

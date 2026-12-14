// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package nodefs answers the file operations of a browser build from a vfs.FS. Go's js/wasm os
// package calls the Node-style globalThis.fs; Install points that at a Table, so code written
// for a disk (the package manager) runs unchanged on the browser's file system.
//
// An open file is held in memory and written back when it is closed or synced, and every handle
// on one path shares that memory. There are no links, owners or locks.
package nodefs

import (
	"errors"
	"hash/fnv"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/waypointmu/waypointmu/vfs"
)

// Open flags, with the values Node gives them; Install publishes them before Go reads them.
const (
	WRONLY    = 0o1
	RDWR      = 0o2
	CREAT     = 0o100
	EXCL      = 0o200
	TRUNC     = 0o1000
	APPEND    = 0o2000
	DIRECTORY = 0o200000
)

const (
	firstFD = 100     // below it are the process's own streams
	maxFile = 1 << 28 // no offset or length beyond this
)

// Info is what stat answers.
type Info struct {
	Dir  bool
	Size int64
	Mode uint32 // permission bits
	Mod  time.Time
	Ino  uint64
}

type node struct {
	path  string
	data  []byte
	dirty bool
	refs  int
}

type handle struct {
	path   string
	n      *node // nil for a directory
	pos    int64
	append bool
	write  bool
}

// Table is the open files over one file system. It is safe for concurrent use.
type Table struct {
	mu    sync.Mutex
	v     vfs.FS
	next  int
	fds   map[int]*handle
	nodes map[string]*node
	mode  map[string]uint32    // permission bits set by the program
	mod   map[string]time.Time // modification times of what was written here
	now   func() time.Time
}

// New is a Table over v.
func New(v vfs.FS) *Table {
	return &Table{v: v, next: firstFD, fds: map[int]*handle{}, nodes: map[string]*node{},
		mode: map[string]uint32{}, mod: map[string]time.Time{}, now: time.Now}
}

// name turns a path into the vfs's name for it, relative to the root.
func name(p string) string {
	c := path.Clean("/" + p)
	if c == "/" {
		return "."
	}
	return c[1:]
}

// errno gives err the code a program expects.
func errno(err error) error {
	var e syscall.Errno
	switch {
	case err == nil:
		return nil
	case errors.As(err, &e):
		return e
	case errors.Is(err, fs.ErrNotExist):
		return syscall.ENOENT
	case errors.Is(err, fs.ErrExist):
		return syscall.EEXIST
	case errors.Is(err, vfs.ErrTooLarge):
		return syscall.EFBIG
	case errors.Is(err, vfs.ErrReadOnly):
		return syscall.EROFS
	case errors.Is(err, fs.ErrPermission), errors.Is(err, vfs.ErrEscape):
		return syscall.EACCES
	}
	return syscall.EIO
}

// lookup finds what is at n: an open file, then the file system. The lock is held.
func (t *Table) lookup(n string) (Info, error) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(n))
	out := Info{Ino: h.Sum64() >> 12, Mod: t.mod[n]} // 52 bits: exact as a JavaScript number
	switch open := t.nodes[n]; {
	case open != nil:
		out.Size = int64(len(open.data))
	case n == ".":
		out.Dir = true
	default:
		fi, err := t.v.Stat(n)
		if err != nil {
			if t.fileAbove(n) {
				return out, syscall.ENOTDIR
			}
			return out, errno(err)
		}
		out.Dir, out.Size = fi.IsDir(), fi.Size()
		if out.Mod.IsZero() {
			out.Mod = fi.ModTime()
		}
	}
	out.Mode = 0o600
	if out.Dir {
		out.Mode, out.Size = 0o700, 0
	}
	if m, ok := t.mode[n]; ok {
		out.Mode = m
	}
	return out, nil
}

// fileAbove reports that a parent of n is a file.
func (t *Table) fileAbove(n string) bool {
	for p := path.Dir(n); p != "."; p = path.Dir(p) {
		if fi, err := t.v.Stat(p); err == nil {
			return !fi.IsDir()
		}
	}
	return false
}

func (t *Table) isDir(n string) error {
	i, err := t.lookup(n)
	if err != nil {
		return err
	}
	if !i.Dir {
		return syscall.ENOTDIR
	}
	return nil
}

func (t *Table) put(n string, data []byte) error {
	if err := t.v.WriteFile(n, data); err != nil {
		return errno(err)
	}
	t.mod[n] = t.now()
	return nil
}

// Open opens p and returns its descriptor.
func (t *Table) Open(p string, flags, perm int) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := name(p)
	writing := flags&(WRONLY|RDWR) != 0
	i, err := t.lookup(n)
	switch {
	case err == nil && flags&CREAT != 0 && flags&EXCL != 0:
		return 0, syscall.EEXIST
	case err == nil && i.Dir && (writing || flags&TRUNC != 0):
		return 0, syscall.EISDIR
	case err == nil && !i.Dir && flags&DIRECTORY != 0:
		return 0, syscall.ENOTDIR
	case errors.Is(err, syscall.ENOENT) && flags&CREAT != 0:
		if err := t.isDir(path.Dir(n)); err != nil {
			return 0, err
		}
		if err := t.put(n, nil); err != nil {
			return 0, err
		}
		if perm != 0 {
			t.mode[n] = uint32(perm) & 0o777
		}
	case err != nil:
		return 0, err
	}
	h := &handle{path: n, append: flags&APPEND != 0, write: writing}
	if !i.Dir {
		nd := t.nodes[n]
		if nd == nil {
			data, err := t.v.ReadFile(n)
			if err != nil {
				return 0, errno(err)
			}
			nd = &node{path: n, data: data}
			t.nodes[n] = nd
		}
		if flags&TRUNC != 0 {
			nd.data, nd.dirty = nil, true
		}
		nd.refs++
		h.n = nd
	}
	fd := t.next
	t.next++
	t.fds[fd] = h
	return fd, nil
}

func (t *Table) handle(fd int) (*handle, error) {
	h := t.fds[fd]
	if h == nil {
		return nil, syscall.EBADF
	}
	return h, nil
}

func (t *Table) file(fd int) (*handle, error) {
	h, err := t.handle(fd)
	if err == nil && h.n == nil {
		err = syscall.EISDIR
	}
	return h, err
}

// Read reads at the handle's position, or at pos when it is not negative.
func (t *Table) Read(fd int, b []byte, pos int64) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	h, err := t.file(fd)
	if err != nil {
		return 0, err
	}
	at := pos
	if pos < 0 {
		at = h.pos
	}
	if at >= int64(len(h.n.data)) {
		return 0, nil
	}
	got := copy(b, h.n.data[at:])
	if pos < 0 {
		h.pos += int64(got)
	}
	return got, nil
}

// Write writes at the handle's position (the end, when it appends), or at pos when not negative.
func (t *Table) Write(fd int, b []byte, pos int64) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	h, err := t.file(fd)
	if err != nil {
		return 0, err
	}
	if !h.write {
		return 0, syscall.EBADF
	}
	at := pos
	if pos < 0 {
		at = h.pos
		if h.append {
			at = int64(len(h.n.data))
		}
	}
	end := at + int64(len(b))
	if at < 0 || end > maxFile {
		return 0, syscall.EFBIG
	}
	if end > int64(len(h.n.data)) {
		h.n.data = append(h.n.data, make([]byte, end-int64(len(h.n.data)))...)
	}
	copy(h.n.data[at:], b)
	h.n.dirty = true
	if pos < 0 {
		h.pos = end
	}
	return len(b), nil
}

func (t *Table) flush(n *node) error {
	if !n.dirty || n.path == "" { // "" is a file removed while open
		return nil
	}
	if err := t.put(n.path, n.data); err != nil {
		return err
	}
	n.dirty = false
	return nil
}

// Sync writes the file back.
func (t *Table) Sync(fd int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	h, err := t.handle(fd)
	if err != nil || h.n == nil {
		return err
	}
	return t.flush(h.n)
}

// Close writes the file back and forgets the descriptor.
func (t *Table) Close(fd int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	h, err := t.handle(fd)
	if err != nil {
		return err
	}
	delete(t.fds, fd)
	if h.n == nil {
		return nil
	}
	err = t.flush(h.n)
	if h.n.refs--; h.n.refs == 0 && t.nodes[h.n.path] == h.n {
		delete(t.nodes, h.n.path)
	}
	return err
}

// Stat describes p.
func (t *Table) Stat(p string) (Info, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lookup(name(p))
}

// Fstat describes an open file.
func (t *Table) Fstat(fd int) (Info, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	h, err := t.handle(fd)
	if err != nil {
		return Info{}, err
	}
	if h.n != nil && h.n.path == "" {
		return Info{Size: int64(len(h.n.data)), Mode: 0o600}, nil
	}
	return t.lookup(h.path)
}

func (t *Table) resize(n *node, size int64) error {
	if size < 0 || size > maxFile {
		return syscall.EINVAL
	}
	if size <= int64(len(n.data)) {
		n.data = n.data[:size]
	} else {
		n.data = append(n.data, make([]byte, size-int64(len(n.data)))...)
	}
	n.dirty = true
	return nil
}

// Ftruncate sets an open file's length.
func (t *Table) Ftruncate(fd int, size int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	h, err := t.file(fd)
	if err != nil {
		return err
	}
	return t.resize(h.n, size)
}

// Truncate sets a file's length.
func (t *Table) Truncate(p string, size int64) error {
	fd, err := t.Open(p, RDWR, 0)
	if err != nil {
		return err
	}
	err = t.Ftruncate(fd, size)
	if cerr := t.Close(fd); err == nil {
		err = cerr
	}
	return err
}

func (t *Table) entries(n string) ([]string, error) {
	list, err := t.v.ReadDir(n)
	if err != nil {
		return nil, errno(err)
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out, nil
}

// Readdir names what is in a folder.
func (t *Table) Readdir(p string) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := name(p)
	if err := t.isDir(n); err != nil {
		return nil, err
	}
	return t.entries(n)
}

// Mkdir makes one folder.
func (t *Table) Mkdir(p string, perm int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := name(p)
	if _, err := t.lookup(n); err == nil {
		return syscall.EEXIST
	}
	if err := t.isDir(path.Dir(n)); err != nil {
		return err
	}
	if err := t.v.Mkdir(n); err != nil {
		return errno(err)
	}
	t.mod[n] = t.now()
	if perm != 0 {
		t.mode[n] = uint32(perm) & 0o777
	}
	return nil
}

// forget drops what is remembered about n, and detaches handles still open on it.
func (t *Table) forget(n string) {
	if nd := t.nodes[n]; nd != nil {
		nd.path = ""
		delete(t.nodes, n)
	}
	delete(t.mode, n)
	delete(t.mod, n)
}

// Unlink removes a file.
func (t *Table) Unlink(p string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := name(p)
	i, err := t.lookup(n)
	if err != nil {
		return err
	}
	if i.Dir {
		return syscall.EISDIR
	}
	if err := t.v.Remove(n); err != nil {
		return errno(err)
	}
	t.forget(n)
	return nil
}

// Rmdir removes an empty folder.
func (t *Table) Rmdir(p string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := name(p)
	if n == "." {
		return syscall.EBUSY
	}
	if err := t.isDir(n); err != nil {
		return err
	}
	list, err := t.entries(n)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return syscall.ENOTEMPTY
	}
	if err := t.v.Remove(n); err != nil {
		return errno(err)
	}
	t.forget(n)
	return nil
}

// move copies from to to and removes from: the file systems underneath cannot all rename folders.
func (t *Table) move(from, to string) error {
	i, err := t.lookup(from)
	if err != nil {
		return err
	}
	if !i.Dir {
		data := []byte(nil)
		if nd := t.nodes[from]; nd != nil {
			data = nd.data
		} else if data, err = t.v.ReadFile(from); err != nil {
			return errno(err)
		}
		if err := t.put(to, data); err != nil {
			return err
		}
	} else {
		if err := t.v.Mkdir(to); err != nil {
			return errno(err)
		}
		list, err := t.entries(from)
		if err != nil {
			return err
		}
		for _, e := range list {
			if err := t.move(path.Join(from, e), path.Join(to, e)); err != nil {
				return err
			}
		}
	}
	mode, hasMode := t.mode[from]
	mod, hasMod := t.mod[from]
	nd := t.nodes[from]
	if err := t.v.Remove(from); err != nil {
		return errno(err)
	}
	delete(t.mode, from)
	delete(t.mod, from)
	delete(t.nodes, from)
	if hasMode {
		t.mode[to] = mode
	}
	if hasMod {
		t.mod[to] = mod // a rename keeps the content's time
	}
	if nd != nil {
		nd.path, t.nodes[to] = to, nd
	}
	return nil
}

// Rename moves a file or folder, replacing a file or an empty folder.
func (t *Table) Rename(oldPath, newPath string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	from, to := name(oldPath), name(newPath)
	src, err := t.lookup(from)
	if err != nil {
		return err
	}
	if from == to {
		return nil
	}
	if from == "." || to == "." || strings.HasPrefix(to, from+"/") {
		return syscall.EINVAL
	}
	if err := t.isDir(path.Dir(to)); err != nil {
		return err
	}
	if dst, err := t.lookup(to); err == nil {
		switch {
		case dst.Dir && !src.Dir:
			return syscall.EISDIR
		case !dst.Dir && src.Dir:
			return syscall.ENOTDIR
		case dst.Dir:
			list, err := t.entries(to)
			if err != nil {
				return err
			}
			if len(list) > 0 {
				return syscall.ENOTEMPTY
			}
		}
		if err := t.v.Remove(to); err != nil {
			return errno(err)
		}
		t.forget(to)
	}
	return t.move(from, to)
}

// Chmod records the permission bits a program asked for.
func (t *Table) Chmod(p string, mode int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := name(p)
	if _, err := t.lookup(n); err != nil {
		return err
	}
	t.mode[n] = uint32(mode) & 0o777
	return nil
}

// Fchmod is Chmod of an open file.
func (t *Table) Fchmod(fd, mode int) error {
	t.mu.Lock()
	h, err := t.handle(fd)
	t.mu.Unlock()
	if err != nil {
		return err
	}
	return t.Chmod(h.path, mode)
}

// Utimes records a modification time.
func (t *Table) Utimes(p string, mod time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := name(p)
	if _, err := t.lookup(n); err != nil {
		return err
	}
	t.mod[n] = mod
	return nil
}

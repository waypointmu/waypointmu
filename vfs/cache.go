// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package vfs

import (
	"bytes"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"sync"
)

// Cached keeps in memory what has been read from an FS, for one whose every operation is costly:
// a browser's storage, where asking about a file is a round trip and no operating system keeps
// the answer. A change made through the Cached drops what it touches; one made some other way is
// told to it with Invalidate. Changes are written straight through.
type Cached struct {
	inner FS
	max   int64 // MaxRead of the inner FS: a kept file over it is refused as the inner FS would

	mu    sync.Mutex
	gen   uint64 // counts changes: a read one overtook is not kept
	stats map[string]cachedStat
	dirs  map[string][]fs.DirEntry
	data  map[string][]byte
	size  int64 // bytes in data

	// Changed, when set, is told each name changed through this Cached, after the change.
	Changed func(name string)
}

type cachedStat struct {
	info fs.FileInfo // nil: there is no such file
}

// What is kept of file contents. Over the total, all of it is dropped and read again as needed.
const (
	cacheFileMax  = 4 << 20
	cacheTotalMax = 48 << 20
)

// NewCached wraps inner; o is the Options inner was opened with.
func NewCached(inner FS, o Options) *Cached {
	if o.MaxRead <= 0 {
		o.MaxRead = DefaultMaxRead
	}
	c := &Cached{inner: inner, max: o.MaxRead}
	c.reset()
	return c
}

func (c *Cached) reset() {
	c.stats, c.dirs, c.data, c.size = map[string]cachedStat{}, map[string][]fs.DirEntry{}, map[string][]byte{}, 0
}

// Invalidate forgets name, everything under it, and the folders above it. A name that is not one
// forgets everything.
func (c *Cached) Invalidate(name string) {
	r, err := clean(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	if err != nil || r == "." {
		c.reset()
		return
	}
	// the folders above: their listings and times changed, and a write may have made them
	for p := r; p != "."; {
		if i := strings.LastIndexByte(p, '/'); i >= 0 {
			p = p[:i]
		} else {
			p = "."
		}
		delete(c.stats, p)
		delete(c.dirs, p)
	}
	under := func(k string) bool { return k == r || strings.HasPrefix(k, r+"/") }
	for k := range c.stats {
		if under(k) {
			delete(c.stats, k)
		}
	}
	for k := range c.dirs {
		if under(k) {
			delete(c.dirs, k)
		}
	}
	for k, b := range c.data {
		if under(k) {
			c.size -= int64(len(b))
			delete(c.data, k)
		}
	}
}

// change runs a change to names, forgetting them before and after it: a read made while it ran
// saw one side or the other.
func (c *Cached) change(do func() error, names ...string) error {
	for _, n := range names {
		c.Invalidate(n)
	}
	err := do()
	for _, n := range names {
		c.Invalidate(n)
		if c.Changed != nil {
			c.Changed(n)
		}
	}
	return err
}

// read returns a file's bytes, which the caller must not change.
func (c *Cached) read(r string) ([]byte, error) {
	c.mu.Lock()
	b, ok := c.data[r]
	st, known := c.stats[r]
	gen := c.gen
	c.mu.Unlock()
	if ok {
		return b, nil
	}
	if known && st.info == nil {
		return nil, fs.ErrNotExist
	}
	b, err := c.inner.ReadFile(r)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if c.gen == gen && errors.Is(err, fs.ErrNotExist) {
			c.stats[r] = cachedStat{}
		}
		return nil, err
	}
	if c.gen == gen && len(b) <= cacheFileMax {
		if c.size+int64(len(b)) > cacheTotalMax {
			c.data, c.size = map[string][]byte{}, 0
		}
		if old, ok := c.data[r]; ok {
			c.size -= int64(len(old))
		}
		c.data[r], c.size = b, c.size+int64(len(b))
	}
	return b, nil
}

func (c *Cached) ReadFile(name string) ([]byte, error) {
	r, err := clean(name)
	if err != nil {
		return nil, err
	}
	b, err := c.read(r)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > c.max {
		return nil, ErrTooLarge
	}
	return bytes.Clone(b), nil
}

func (c *Cached) Open(name string) (fs.File, error) {
	r, err := clean(name)
	if err != nil {
		return nil, err
	}
	info, err := c.Stat(r)
	if err != nil {
		return nil, err
	}
	// a folder, and a file over the read cap (which Open may still give), are the inner FS's
	if info.IsDir() || info.Size() > c.max {
		return c.inner.Open(r)
	}
	b, err := c.read(r)
	if err != nil {
		return nil, err
	}
	return &cachedFile{Reader: bytes.NewReader(b), info: info}, nil
}

type cachedFile struct {
	*bytes.Reader
	info fs.FileInfo
}

func (f *cachedFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *cachedFile) Close() error               { return nil }

func (c *Cached) Stat(name string) (fs.FileInfo, error) {
	r, err := clean(name)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	st, ok := c.stats[r]
	gen := c.gen
	c.mu.Unlock()
	if ok {
		if st.info == nil {
			return nil, fs.ErrNotExist
		}
		return st.info, nil
	}
	info, err := c.inner.Stat(r)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen == gen {
		switch {
		case err == nil:
			c.stats[r] = cachedStat{info}
		case errors.Is(err, fs.ErrNotExist):
			c.stats[r] = cachedStat{}
		}
	}
	return info, err
}

func (c *Cached) ReadDir(name string) ([]fs.DirEntry, error) {
	r, err := clean(name)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	d, ok := c.dirs[r]
	gen := c.gen
	c.mu.Unlock()
	if ok {
		return slices.Clone(d), nil
	}
	d, err = c.inner.ReadDir(r)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen == gen {
		c.dirs[r] = d
	}
	return slices.Clone(d), nil
}

func (c *Cached) WriteFile(name string, b []byte) error {
	return c.change(func() error { return c.inner.WriteFile(name, b) }, name)
}

func (c *Cached) Append(name string, b []byte) error {
	return c.change(func() error { return c.inner.Append(name, b) }, name)
}

func (c *Cached) Remove(name string) error {
	return c.change(func() error { return c.inner.Remove(name) }, name)
}

func (c *Cached) Rename(old, newName string) error {
	return c.change(func() error { return c.inner.Rename(old, newName) }, old, newName)
}

func (c *Cached) Mkdir(name string) error {
	return c.change(func() error { return c.inner.Mkdir(name) }, name)
}

func (c *Cached) Real(name string) (string, error) { return c.inner.Real(name) }

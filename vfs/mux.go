// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"io/fs"
	"sort"
	"strings"
)

// Mux joins several FS under one name space: the owner's own folder at "/", and folders mounted
// at prefixes such as "/profile" (a world's shared Mudlet folder) or "/granted/<name>" (a folder
// the user granted). The longest matching prefix wins.
type Mux struct {
	mounts []mount // longest prefix first
}

type mount struct {
	prefix string // "" for the root mount, else "/profile", "/granted/maps", ...
	fs     FS
}

// NewMux makes a Mux whose root is own (nil for none).
func NewMux(own FS) *Mux {
	m := &Mux{}
	if own != nil {
		m.mounts = append(m.mounts, mount{"", own})
	}
	return m
}

// Mount adds f at prefix (e.g. "/profile", "/granted/maps"), replacing an earlier one.
func (m *Mux) Mount(prefix string, f FS) error {
	c, err := clean(prefix)
	if err != nil || c == "." {
		return ErrEscape
	}
	p := "/" + c
	for i := range m.mounts {
		if m.mounts[i].prefix == p {
			m.mounts[i].fs = f
			return nil
		}
	}
	m.mounts = append(m.mounts, mount{p, f})
	sort.SliceStable(m.mounts, func(i, j int) bool { return len(m.mounts[i].prefix) > len(m.mounts[j].prefix) })
	return nil
}

// Unmount removes the mount at prefix.
func (m *Mux) Unmount(prefix string) {
	c, err := clean(prefix)
	if err != nil {
		return
	}
	p := "/" + c
	for i := range m.mounts {
		if m.mounts[i].prefix == p {
			m.mounts = append(m.mounts[:i], m.mounts[i+1:]...)
			return
		}
	}
}

func (m *Mux) route(name string) (FS, string, string, error) {
	c, err := clean(name)
	if err != nil {
		return nil, "", "", err
	}
	full := "/"
	if c != "." {
		full = "/" + c
	}
	for _, mt := range m.mounts {
		if mt.prefix == "" {
			return mt.fs, full, "", nil
		}
		if full == mt.prefix || strings.HasPrefix(full, mt.prefix+"/") {
			return mt.fs, strings.TrimPrefix(full, mt.prefix), mt.prefix, nil
		}
	}
	return nil, "", "", ErrNoMount
}

func (m *Mux) Open(name string) (fs.File, error) {
	f, n, _, err := m.route(name)
	if err != nil {
		return nil, err
	}
	return f.Open(n)
}

func (m *Mux) ReadFile(name string) ([]byte, error) {
	f, n, _, err := m.route(name)
	if err != nil {
		return nil, err
	}
	return f.ReadFile(n)
}

func (m *Mux) WriteFile(name string, b []byte) error {
	f, n, _, err := m.route(name)
	if err != nil {
		return err
	}
	return f.WriteFile(n, b)
}

func (m *Mux) Append(name string, b []byte) error {
	f, n, _, err := m.route(name)
	if err != nil {
		return err
	}
	return f.Append(n, b)
}

func (m *Mux) Remove(name string) error {
	f, n, _, err := m.route(name)
	if err != nil {
		return err
	}
	return f.Remove(n)
}

func (m *Mux) Rename(old, newName string) error {
	f1, n1, p1, err := m.route(old)
	if err != nil {
		return err
	}
	_, n2, p2, err := m.route(newName)
	if err != nil {
		return err
	}
	if p1 != p2 {
		return ErrCrossMount
	}
	return f1.Rename(n1, n2)
}

func (m *Mux) Mkdir(name string) error {
	f, n, _, err := m.route(name)
	if err != nil {
		return err
	}
	return f.Mkdir(n)
}

func (m *Mux) ReadDir(name string) ([]fs.DirEntry, error) {
	f, n, _, err := m.route(name)
	if err != nil {
		return nil, err
	}
	return f.ReadDir(n)
}

func (m *Mux) Stat(name string) (fs.FileInfo, error) {
	f, n, _, err := m.route(name)
	if err != nil {
		return nil, err
	}
	return f.Stat(n)
}

func (m *Mux) Real(name string) (string, error) {
	f, n, _, err := m.route(name)
	if err != nil {
		return "", err
	}
	return f.Real(n)
}

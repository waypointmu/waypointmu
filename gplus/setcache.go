// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"slices"
	"sync"

	"github.com/waypointmu/gmcpkg/gmcpplus"
)

// A package's layouts are parsed once however often it is loaded (a reconnection, a second
// world): parsing a large package's takes a good part of a second in a browser. An answer is
// used again only while every file it was read from holds the same bytes, and every file it
// found missing is still missing, so a developer's folder or a damaged release is read anew.
// A Set is not changed by use, so worlds share it.
const (
	cachedSets     = 16
	cachedSetBytes = 16 << 20 // of their sources
)

var sets struct {
	sync.Mutex
	list []*cachedSet // the last used at the end
}

type cachedSet struct {
	dir, profile string
	files        []readFile
	size         int
	set          gmcpplus.Set
	problems     []gmcpplus.Problem
}

// readFile is a file as gmcpplus.Read found it; missing: there was none.
type readFile struct {
	name    string
	data    []byte
	missing bool
}

// noting records what is read of an FS.
type noting struct {
	fsys  fs.FS
	files []readFile
	size  int
	lost  bool // something was not read whole: the answer cannot be checked later
}

func (n *noting) Open(name string) (fs.File, error) {
	f, err := n.fsys.Open(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			n.files = append(n.files, readFile{name: name, missing: true})
		} else {
			n.lost = true
		}
		return nil, err
	}
	b, err := readLimited(f)
	if err != nil {
		f.Close()
		n.lost = true
		return nil, err
	}
	if len(b) > gmcpplus.MaxFile {
		n.lost = true // the caller refuses it
	}
	n.files = append(n.files, readFile{name: name, data: b})
	n.size += len(b)
	return &held{f, bytes.NewReader(b)}, nil
}

// held is a file whose bytes are the ones noted.
type held struct {
	fs.File
	r *bytes.Reader
}

func (h *held) Read(b []byte) (int, error) { return h.r.Read(b) }

// readLimited reads as far as gmcpplus.Read does, and one byte on.
func readLimited(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, gmcpplus.MaxFile+1))
}

func (c *cachedSet) current(fsys fs.FS) bool {
	for _, f := range c.files {
		now, err := fsys.Open(f.name)
		if f.missing {
			if !errors.Is(err, fs.ErrNotExist) {
				if err == nil {
					now.Close()
				}
				return false
			}
			continue
		}
		if err != nil {
			return false
		}
		b, err := readLimited(now)
		now.Close()
		if err != nil || !bytes.Equal(b, f.data) {
			return false
		}
	}
	return true
}

// readSet is gmcpplus.Read of the package in dir, which fsys is.
func readSet(dir string, fsys fs.FS, profile string) (gmcpplus.Set, []gmcpplus.Problem, error) {
	sets.Lock()
	defer sets.Unlock()
	if i := slices.IndexFunc(sets.list, func(c *cachedSet) bool { return c.dir == dir && c.profile == profile }); i >= 0 {
		c := sets.list[i]
		sets.list = slices.Delete(sets.list, i, i+1)
		if c.current(fsys) {
			sets.list = append(sets.list, c)
			return c.set, c.problems, nil
		}
	}
	n := &noting{fsys: fsys}
	set, problems, err := gmcpplus.Read(n, profile)
	if err != nil || n.lost || n.size > cachedSetBytes {
		return set, problems, err
	}
	sets.list = append(sets.list, &cachedSet{dir, profile, n.files, n.size, set, problems})
	total := 0
	for _, c := range sets.list {
		total += c.size
	}
	for len(sets.list) > cachedSets || total > cachedSetBytes {
		total -= sets.list[0].size
		sets.list = slices.Delete(sets.list, 0, 1)
	}
	return set, problems, nil
}

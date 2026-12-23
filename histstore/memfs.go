// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
)

// MemFS is an in-memory FS: the store's tests run on it as well as on the operating system's
// files, and it is the fallback for a browser without persistent storage. It is safe for
// concurrent use.
type MemFS struct {
	mu    sync.Mutex
	files map[string]*memData
	dirs  map[string]bool
	locks map[string]bool
}

type memData struct {
	mu sync.Mutex
	b  []byte
}

// NewMemFS returns an empty MemFS.
func NewMemFS() *MemFS {
	return &MemFS{files: map[string]*memData{}, dirs: map[string]bool{".": true}, locks: map[string]bool{}}
}

func norm(name string) string {
	c := path.Clean(name)
	if c == "/" || c == "" {
		return "."
	}
	return strings.TrimPrefix(c, "/")
}

// Clone returns an independent copy of the files (locks are not copied): a crashed process's
// disk, for tests.
func (m *MemFS) Clone() *MemFS {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := NewMemFS()
	for k := range m.dirs {
		n.dirs[k] = true
	}
	for k, f := range m.files {
		f.mu.Lock()
		n.files[k] = &memData{b: append([]byte(nil), f.b...)}
		f.mu.Unlock()
	}
	return n
}

// Files lists every file name (sorted), for tests.
func (m *MemFS) Files() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.files {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (m *MemFS) MkdirAll(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for d := norm(dir); d != "."; d = path.Dir(d) {
		m.dirs[d] = true
	}
	return nil
}

func (m *MemFS) OpenFile(name string, create bool) (File, error) {
	name = norm(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.files[name]
	if !ok {
		if !create {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}
		if !m.dirs[path.Dir(name)] {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}
		d = &memData{}
		m.files[name] = d
	}
	return &memFile{d: d}, nil
}

func (m *MemFS) ReadFile(name string) ([]byte, error) {
	name = norm(name)
	m.mu.Lock()
	d, ok := m.files[name]
	m.mu.Unlock()
	if !ok {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]byte(nil), d.b...), nil
}

func (m *MemFS) WriteFileAtomic(name string, data []byte) error {
	name = norm(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirs[path.Dir(name)] {
		return &fs.PathError{Op: "write", Path: name, Err: fs.ErrNotExist}
	}
	m.files[name] = &memData{b: append([]byte(nil), data...)}
	return nil
}

func (m *MemFS) Rename(a, b string) error {
	a, b = norm(a), norm(b)
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.files[a]
	if !ok {
		return &fs.PathError{Op: "rename", Path: a, Err: fs.ErrNotExist}
	}
	m.files[b] = d
	delete(m.files, a)
	return nil
}

func (m *MemFS) Remove(name string) error {
	name = norm(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.files[name]; ok {
		delete(m.files, name)
		return nil
	}
	if m.dirs[name] {
		delete(m.dirs, name)
		return nil
	}
	return &fs.PathError{Op: "remove", Path: name, Err: fs.ErrNotExist}
}

func (m *MemFS) RemoveAll(name string) error {
	name = norm(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	pre := name + "/"
	for k := range m.files {
		if k == name || strings.HasPrefix(k, pre) {
			delete(m.files, k)
		}
	}
	for k := range m.dirs {
		if k != "." && (k == name || strings.HasPrefix(k, pre)) {
			delete(m.dirs, k)
		}
	}
	return nil
}

func (m *MemFS) ReadDir(dir string) ([]DirEntry, error) {
	dir = norm(dir)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirs[dir] {
		return nil, &fs.PathError{Op: "readdir", Path: dir, Err: fs.ErrNotExist}
	}
	var out []DirEntry
	for k := range m.files {
		if path.Dir(k) == dir {
			out = append(out, DirEntry{Name: path.Base(k)})
		}
	}
	for k := range m.dirs {
		if k != "." && path.Dir(k) == dir {
			out = append(out, DirEntry{Name: path.Base(k), IsDir: true})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *MemFS) SyncDir(string) error { return nil }

func (m *MemFS) Lock(name string) (io.Closer, error) {
	name = norm(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locks[name] {
		return nil, ErrInUse
	}
	m.locks[name] = true
	return closerFunc(func() error {
		m.mu.Lock()
		delete(m.locks, name)
		m.mu.Unlock()
		return nil
	}), nil
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

type memFile struct{ d *memData }

func (f *memFile) ReadAt(p []byte, off int64) (int, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if off >= int64(len(f.d.b)) {
		return 0, io.EOF
	}
	n := copy(p, f.d.b[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (f *memFile) WriteAt(p []byte, off int64) (int, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if end := off + int64(len(p)); end > int64(len(f.d.b)) {
		f.d.b = append(f.d.b, make([]byte, end-int64(len(f.d.b)))...)
	}
	copy(f.d.b[off:], p)
	return len(p), nil
}

func (f *memFile) Sync() error  { return nil }
func (f *memFile) Close() error { return nil }
func (f *memFile) Truncate(n int64) error {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	if n < int64(len(f.d.b)) {
		f.d.b = f.d.b[:n]
	} else {
		f.d.b = append(f.d.b, make([]byte, n-int64(len(f.d.b)))...)
	}
	return nil
}
func (f *memFile) Size() (int64, error) {
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	return int64(len(f.d.b)), nil
}

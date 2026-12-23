// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package histstore

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
)

// osFS is FS over a directory of the operating system.
type osFS struct{ root string }

// OSFS returns an FS rooted at the directory root.
func OSFS(root string) FS { return osFS{root: root} }

func (o osFS) path(name string) string {
	if name == "" || name == "." {
		return o.root
	}
	return filepath.Join(o.root, filepath.FromSlash(name))
}

func (o osFS) MkdirAll(dir string) error { return os.MkdirAll(o.path(dir), 0o700) }

func (o osFS) OpenFile(name string, create bool) (File, error) {
	flag := os.O_RDWR
	if create {
		flag |= os.O_CREATE
	}
	f, err := os.OpenFile(o.path(name), flag, 0o600)
	if err != nil {
		return nil, err
	}
	return osFile{f}, nil
}

func (o osFS) ReadFile(name string) ([]byte, error) { return os.ReadFile(o.path(name)) }

func (o osFS) WriteFileAtomic(name string, data []byte) error {
	p := o.path(name)
	tmp := p + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return o.SyncDir(filepath.ToSlash(filepath.Dir(name)))
}

func (o osFS) Rename(a, b string) error { return os.Rename(o.path(a), o.path(b)) }
func (o osFS) Remove(name string) error { return os.Remove(o.path(name)) }
func (o osFS) RemoveAll(name string) error {
	return os.RemoveAll(o.path(name))
}

func (o osFS) ReadDir(dir string) ([]DirEntry, error) {
	es, err := os.ReadDir(o.path(dir))
	if err != nil {
		return nil, err
	}
	out := make([]DirEntry, len(es))
	for i, e := range es {
		out[i] = DirEntry{Name: e.Name(), IsDir: e.IsDir()}
	}
	return out, nil
}

func (o osFS) SyncDir(dir string) error {
	f, err := os.Open(o.path(dir))
	if err != nil {
		return err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return nil // some platforms (Windows, some network shares) cannot sync a directory
	}
	return nil
}

func (o osFS) Lock(name string) (io.Closer, error) {
	l, err := lockFile(o.path(name))
	if err != nil {
		return nil, err
	}
	return l, nil
}

type osFile struct{ *os.File }

func (f osFile) Size() (int64, error) {
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

func pidBytes() []byte { return []byte(strconv.Itoa(os.Getpid()) + "\n") }

// Open opens (creating) the history folder dir on the operating system's files: callers pass
// <data folder>/history. See OpenFS.
func Open(dir string, o Options) (*Store, error) { return OpenFS(OSFS(dir), o) }

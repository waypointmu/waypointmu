// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tf

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/vfs"
)

// FSAdapter adapts a vfs.FS to gtfparser.FS, so the interpreter loads and saves files through the
// virtual file system (the browser build: OPFS). A client sets it on the interpreter with
// in.FS = tf.FSAdapter(myFS); when it is left nil, the interpreter uses the host's files directly.
func FSAdapter(f vfs.FS) gtfparser.FS { return vfsFS{FS: f} }

// FSAdapterDir resolves relative names against dir (the library's folder while it loads, then the
// user's home). Absolute names are used as they are.
func FSAdapterDir(f vfs.FS, dir string) gtfparser.FS { return vfsFS{FS: f, dir: dir} }

type vfsFS struct {
	vfs.FS
	dir string
}

func (v vfsFS) resolve(name string) string {
	if v.dir == "" || path.IsAbs(name) {
		return name
	}
	return path.Join(v.dir, name)
}

// Open reads a file; vfs.FS.Open's fs.File already satisfies io.ReadCloser.
func (v vfsFS) Open(name string) (io.ReadCloser, error) { return v.FS.Open(v.resolve(name)) }

// OpenFile buffers writes and flushes them on Close, since vfs.FS offers whole-file writes rather
// than open file streams. That matches every gtfparser caller, which closes the file it opened.
func (v vfsFS) OpenFile(name string, appendMode bool) (io.WriteCloser, error) {
	return &vfsWriter{fs: v.FS, name: v.resolve(name), appendMode: appendMode}, nil
}

func (v vfsFS) Stat(name string) (os.FileInfo, error) {
	fi, err := v.FS.Stat(v.resolve(name))
	if err != nil {
		return nil, err
	}
	return osInfo{fi}, nil
}

type vfsWriter struct {
	fs         vfs.FS
	name       string
	appendMode bool
	buf        bytes.Buffer
	done       bool
}

func (w *vfsWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }

func (w *vfsWriter) Close() error {
	if w.done {
		return nil
	}
	w.done = true
	if w.appendMode {
		return w.fs.Append(w.name, w.buf.Bytes())
	}
	return w.fs.WriteFile(w.name, w.buf.Bytes())
}

// osInfo adapts an fs.FileInfo to an os.FileInfo (the two differ only in Mode's type).
type osInfo struct{ fs.FileInfo }

func (o osInfo) Mode() os.FileMode { return os.FileMode(o.FileInfo.Mode()) }

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js && wasm

package vfs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"syscall/js"
	"time"
)

// opfs is an FS over the browser's Origin Private File System (OPFS): real persistent files and
// directories on the player's device, reached through the File System Access API. It is the web
// build's file system (docs/design/31-web-client.md); vfs.Mem is only its test double.
//
// Every OPFS call is asynchronous JavaScript; the Go side blocks on a channel until the promise
// settles (await below), which is fine because Go's js/wasm runtime yields to the event loop
// while a goroutine is blocked. For simplicity the first cut reads whole files and rewrites them
// on write, which is acceptable under the vfs size caps; a later cut can use the synchronous
// access handles (createSyncAccessHandle) for streaming.
type opfs struct {
	o    Options
	root js.Value // FileSystemDirectoryHandle

	// Every lookup of a handle is a round trip to the browser, and a path is walked one folder
	// at a time, so the folders found are remembered. gen counts removals: a walk that one
	// overtook remembers nothing.
	mu   sync.Mutex
	dirs map[string]js.Value
	gen  int
}

// OpenOPFS opens the origin's OPFS root as an FS.
func OpenOPFS(o Options) (FS, error) {
	storage := js.Global().Get("navigator").Get("storage")
	if storage.IsUndefined() || storage.IsNull() {
		return nil, errors.New("vfs: navigator.storage is not available")
	}
	root, err := await(storage.Call("getDirectory"))
	if err != nil {
		return nil, fmt.Errorf("vfs: opfs: %w", err)
	}
	if o.MaxRead <= 0 {
		o.MaxRead = DefaultMaxRead
	}
	if o.MaxFile <= 0 {
		o.MaxFile = DefaultMaxFile
	}
	return shared(NewCached(&opfs{o: o, root: root}, o)), nil
}

// shared keeps the caches of the page's other tabs right: each tells the others what it changed.
func shared(c *Cached) *Cached {
	ctor := js.Global().Get("BroadcastChannel")
	if ctor.IsUndefined() {
		return c
	}
	ch := ctor.New("wpmu-vfs")
	ch.Set("onmessage", js.FuncOf(func(_ js.Value, args []js.Value) any {
		c.Invalidate(args[0].Get("data").String())
		return nil
	}))
	c.Changed = func(name string) { ch.Call("postMessage", name) }
	return c
}

func (f *opfs) rel(name string) (string, error) { return clean(name) }

func (f *opfs) writable() error {
	if f.o.ReadOnly {
		return ErrReadOnly
	}
	return nil
}

// dirHandle returns a child directory handle, creating it when create is set.
func (f *opfs) dirHandle(dir js.Value, name string, create bool) (js.Value, error) {
	opts := js.ValueOf(map[string]any{"create": create})
	return await(dir.Call("getDirectoryHandle", name, opts))
}

// fileHandle returns a child file handle, creating it when create is set.
func (f *opfs) fileHandle(dir js.Value, name string, create bool) (js.Value, error) {
	opts := js.ValueOf(map[string]any{"create": create})
	return await(dir.Call("getFileHandle", name, opts))
}

// walk returns the handle of the folder segs names, creating the missing ones when create is set.
// A folder another tab removed leaves a remembered handle that no longer works, so a failed walk
// that started from one is made again from the root.
func (f *opfs) walk(segs []string, create bool) (js.Value, error) {
	f.mu.Lock()
	gen, at, dir := f.gen, 0, f.root
	for i := len(segs); i > 0; i-- {
		if d, ok := f.dirs[strings.Join(segs[:i], "/")]; ok {
			at, dir = i, d
			break
		}
	}
	f.mu.Unlock()
	for i := at; i < len(segs); i++ {
		d, err := f.dirHandle(dir, segs[i], create)
		if err != nil {
			if at > 0 {
				f.forget(strings.Join(segs[:at], "/"))
				return f.walk(segs, create)
			}
			return js.Undefined(), err
		}
		dir = d
		f.mu.Lock()
		if f.gen == gen {
			if f.dirs == nil {
				f.dirs = map[string]js.Value{}
			}
			f.dirs[strings.Join(segs[:i+1], "/")] = d
		}
		f.mu.Unlock()
	}
	return dir, nil
}

// forget drops the remembered handles of name and everything under it.
func (f *opfs) forget(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	for k := range f.dirs {
		if k == name || strings.HasPrefix(k, name+"/") {
			delete(f.dirs, k)
		}
	}
}

// parentCreate is parentAndBase for writers: it creates the parent directories it walks through.
func (f *opfs) parentCreate(name string) (js.Value, string, error) {
	segs := strings.Split(name, "/")
	dir, err := f.walk(segs[:len(segs)-1], true)
	return dir, segs[len(segs)-1], err
}

// parentAndBase walks to the parent directory of name and returns it with the base name.
func (f *opfs) parentAndBase(name string) (js.Value, string, error) {
	segs := strings.Split(name, "/")
	dir, err := f.walk(segs[:len(segs)-1], false)
	return dir, segs[len(segs)-1], err
}

// readAll reads a file handle's bytes.
func (f *opfs) readAll(fh js.Value) ([]byte, error) {
	file, err := await(fh.Call("getFile"))
	if err != nil {
		return nil, err
	}
	ab, err := await(file.Call("arrayBuffer"))
	if err != nil {
		return nil, err
	}
	u8 := js.Global().Get("Uint8Array").New(ab)
	b := make([]byte, u8.Get("length").Int())
	js.CopyBytesToGo(b, u8)
	return b, nil
}

func (f *opfs) Open(name string) (fs.File, error) {
	r, err := f.rel(name)
	if err != nil {
		return nil, err
	}
	if r == "." {
		return &opfsFile{name: r, dir: true, size: 0}, nil
	}
	dir, base, err := f.parentAndBase(r)
	if err != nil {
		return nil, opfsErr(err)
	}
	fh, err := f.fileHandle(dir, base, false)
	if err != nil {
		return nil, opfsErr(err)
	}
	b, err := f.readAll(fh)
	if err != nil {
		return nil, opfsErr(err)
	}
	return &opfsFile{name: r, r: bytes.NewReader(b), size: int64(len(b))}, nil
}

func (f *opfs) ReadFile(name string) ([]byte, error) {
	r, err := f.rel(name)
	if err != nil {
		return nil, err
	}
	dir, base, err := f.parentAndBase(r)
	if err != nil {
		return nil, opfsErr(err)
	}
	fh, err := f.fileHandle(dir, base, false)
	if err != nil {
		return nil, opfsErr(err)
	}
	b, err := f.readAll(fh)
	if err != nil {
		return nil, opfsErr(err)
	}
	if int64(len(b)) > f.o.MaxRead {
		return nil, ErrTooLarge
	}
	return b, nil
}

func (f *opfs) WriteFile(name string, b []byte) error {
	if err := f.writable(); err != nil {
		return err
	}
	if int64(len(b)) > f.o.MaxFile {
		return ErrTooLarge
	}
	r, err := f.rel(name)
	if err != nil {
		return err
	}
	dir, base, err := f.parentCreate(r)
	if err != nil {
		return opfsErr(err)
	}
	fh, err := f.fileHandle(dir, base, true)
	if err != nil {
		return opfsErr(err)
	}
	return f.write(fh, b)
}

func (f *opfs) Append(name string, b []byte) error {
	if err := f.writable(); err != nil {
		return err
	}
	r, err := f.rel(name)
	if err != nil {
		return err
	}
	dir, base, err := f.parentCreate(r)
	if err != nil {
		return opfsErr(err)
	}
	fh, err := f.fileHandle(dir, base, true)
	if err != nil {
		return opfsErr(err)
	}
	old, err := f.readAll(fh)
	if err != nil {
		return opfsErr(err)
	}
	if int64(len(old)+len(b)) > f.o.MaxFile {
		return ErrTooLarge
	}
	return f.write(fh, append(old, b...))
}

// write writes b to a file handle through a writable stream.
func (f *opfs) write(fh js.Value, b []byte) error {
	w, err := await(fh.Call("createWritable"))
	if err != nil {
		return opfsErr(err)
	}
	u8 := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(u8, b)
	if _, err := await(w.Call("write", u8)); err != nil {
		return opfsErr(err)
	}
	if _, err := await(w.Call("close")); err != nil {
		return opfsErr(err)
	}
	return nil
}

func (f *opfs) Remove(name string) error {
	if err := f.writable(); err != nil {
		return err
	}
	r, err := f.rel(name)
	if err != nil {
		return err
	}
	if r == "." {
		return fmt.Errorf("%w: cannot remove the folder itself", ErrEscape)
	}
	dir, base, err := f.parentAndBase(r)
	if err != nil {
		return opfsErr(err)
	}
	f.forget(r)
	defer f.forget(r) // also what a walk remembered while the removal ran
	if _, err := await(dir.Call("removeEntry", base, js.ValueOf(map[string]any{"recursive": true}))); err != nil {
		return opfsErr(err)
	}
	return nil
}

func (f *opfs) Mkdir(name string) error {
	if err := f.writable(); err != nil {
		return err
	}
	r, err := f.rel(name)
	if err != nil {
		return err
	}
	dir, base, err := f.parentAndBase(r)
	if err != nil {
		return opfsErr(err)
	}
	if _, err := f.dirHandle(dir, base, true); err != nil {
		return opfsErr(err)
	}
	return nil
}

func (f *opfs) ReadDir(name string) ([]fs.DirEntry, error) {
	r, err := f.rel(name)
	if err != nil {
		return nil, err
	}
	dir := f.root
	if r != "." {
		dir, _, err = f.parentAndBase(r)
		if err != nil {
			return nil, opfsErr(err)
		}
		d, err := f.dirHandle(dir, last(r), false)
		if err != nil {
			return nil, opfsErr(err)
		}
		dir = d
	}
	it := dir.Call("entries")
	var out []fs.DirEntry
	for {
		next, err := await(it.Call("next"))
		if err != nil {
			return nil, opfsErr(err)
		}
		if next.Get("done").Bool() {
			return out, nil
		}
		kv := next.Get("value")
		name := kv.Index(0).String()
		isDir := kv.Index(1).Get("kind").String() == "directory"
		out = append(out, memDirEntry{name: name, dir: isDir})
	}
}

func (f *opfs) Stat(name string) (fs.FileInfo, error) {
	r, err := f.rel(name)
	if err != nil {
		return nil, err
	}
	if r == "." {
		return memInfo{name: ".", dir: true}, nil
	}
	dir, base, err := f.parentAndBase(r)
	if err != nil {
		return nil, opfsErr(err)
	}
	if dh, err := f.dirHandle(dir, base, false); err == nil {
		_ = dh
		return memInfo{name: base, dir: true}, nil
	}
	fh, err := f.fileHandle(dir, base, false)
	if err != nil {
		return nil, opfsErr(err)
	}
	file, err := await(fh.Call("getFile"))
	if err != nil {
		return nil, opfsErr(err)
	}
	return memInfo{name: base, size: int64(file.Get("size").Int()), mod: time.UnixMilli(int64(file.Get("lastModified").Float()))}, nil
}

// Rename moves a file within the tree. OPFS has no rename, so a file is copied and the old one
// removed; directories are not supported yet.
func (f *opfs) Rename(old, newName string) error {
	if err := f.writable(); err != nil {
		return err
	}
	from, err := f.rel(old)
	if err != nil {
		return err
	}
	to, err := f.rel(newName)
	if err != nil {
		return err
	}
	if from == "." || to == "." {
		return fmt.Errorf("%w: cannot rename the folder itself", ErrEscape)
	}
	b, err := f.ReadFile(old)
	if err != nil {
		return err
	}
	if err := f.WriteFile(newName, b); err != nil {
		return err
	}
	return f.Remove(old)
}

func (f *opfs) Real(name string) (string, error) {
	r, err := f.rel(name)
	if err != nil {
		return "", err
	}
	return r, nil
}

func last(name string) string {
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		return name[i+1:]
	}
	return name
}

// mapErr turns an OPFS DOMException into the vfs error space.
func opfsErr(err error) error {
	var je jsError
	if errors.As(err, &je) {
		switch je.name {
		case "NotFoundError":
			return fs.ErrNotExist
		case "TypeMismatchError":
			return fmt.Errorf("vfs: %s", je.msg)
		case "NotAllowedError":
			return ErrReadOnly
		}
		return fmt.Errorf("vfs: %s (%s)", je.msg, je.name)
	}
	return err
}

type jsError struct {
	name string
	msg  string
}

func (e jsError) Error() string { return e.msg }

// await blocks the current goroutine until the promise p settles, returning its result or error.
// js.FuncOf callbacks that fill the channel run on the browser event loop while Go yields.
func await(p js.Value) (js.Value, error) {
	type res struct {
		v   js.Value
		err error
	}
	ch := make(chan res, 1)
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- res{v: args[0]}
		return nil
	})
	no := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- res{err: fromJS(args[0])}
		return nil
	})
	p.Call("then", ok, no)
	r := <-ch
	ok.Release()
	no.Release()
	return r.v, r.err
}

func fromJS(v js.Value) error {
	if v.Type() == js.TypeString {
		return errors.New(v.String())
	}
	name := v.Get("name").String()
	msg := v.Get("message").String()
	if msg == "" {
		msg = name
	}
	return jsError{name: name, msg: msg}
}

type opfsFile struct {
	name string
	r    *bytes.Reader
	size int64
	dir  bool
}

func (f *opfsFile) Read(p []byte) (int, error) {
	if f.r == nil {
		return 0, fs.ErrInvalid
	}
	return f.r.Read(p)
}

func (f *opfsFile) Seek(off int64, whence int) (int64, error) {
	if f.r == nil {
		return 0, fs.ErrInvalid
	}
	return f.r.Seek(off, whence)
}

func (f *opfsFile) Close() error { return nil }

func (f *opfsFile) Stat() (fs.FileInfo, error) {
	return memInfo{name: f.name, size: f.size, dir: f.dir}, nil
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js && wasm

package nodefs

import (
	"errors"
	"path"
	"syscall"
	"syscall/js"
	"time"

	"github.com/waypointmu/waypointmu/vfs"
)

// Install points globalThis.fs and the working folder at v. The page must give
// globalThis.fs.constants their values (O_WRONLY 1, O_RDWR 2, O_CREAT 64, O_EXCL 128,
// O_TRUNC 512, O_APPEND 1024, O_DIRECTORY 65536) before the engine starts, for Go reads them
// then. The process's own output (descriptors 0 to 2) still goes where it did.
//
// Go waits for each answer, so no file may be touched from inside a synchronous JavaScript
// callback: it could never be answered.
func Install(v vfs.FS, cwd string) *Table {
	t := New(v)
	g := js.Global()
	jsfs := g.Get("fs")

	// The flag values are the runtime's: the page's (see above), or Node's own under a test.
	constants := jsfs.Get("constants")
	values := []struct {
		name string
		ours int
	}{{"O_WRONLY", WRONLY}, {"O_RDWR", RDWR}, {"O_CREAT", CREAT}, {"O_EXCL", EXCL}, {"O_TRUNC", TRUNC}, {"O_APPEND", APPEND}, {"O_DIRECTORY", DIRECTORY}}
	theirs := make([]int, len(values))
	for i, v := range values {
		theirs[i] = constants.Get(v.name).Int()
	}
	flags := func(given int) int {
		out := 0
		for i, v := range values {
			if theirs[i] > 0 && given&theirs[i] == theirs[i] {
				out |= v.ours
			}
		}
		return out
	}

	// op runs fn away from the caller and hands its answer to the callback, Node's way.
	op := func(method string, fn func(a []js.Value) (any, error)) {
		jsfs.Set(method, js.FuncOf(func(_ js.Value, args []js.Value) any {
			callback := args[len(args)-1]
			go func() {
				result, err := fn(args[:len(args)-1])
				if err != nil {
					callback.Invoke(jsError(err))
					return
				}
				callback.Invoke(js.Null(), result)
			}()
			return nil
		}))
	}
	str := func(a js.Value) string {
		p := a.String()
		if !path.IsAbs(p) {
			p = path.Join(cwd, p)
		}
		return p
	}
	position := func(a js.Value) int64 {
		if a.Type() != js.TypeNumber {
			return -1
		}
		return int64(a.Float())
	}

	// the streams keep the functions wasm_exec or Node gave them
	ownWrite := jsfs.Get("write").Call("bind", jsfs)
	ownRead := jsfs.Get("read")
	if ownRead.Type() == js.TypeFunction {
		ownRead = ownRead.Call("bind", jsfs)
	}

	jsfs.Set("write", js.FuncOf(func(_ js.Value, a []js.Value) any {
		fd := a[0].Int()
		if fd <= 2 {
			ownWrite.Invoke(a[0], a[1], a[2], a[3], a[4], a[5])
			return nil
		}
		b := make([]byte, a[3].Int())
		js.CopyBytesToGo(b, a[1].Call("subarray", a[2].Int()))
		pos, callback := position(a[4]), a[5]
		go func() {
			n, err := t.Write(fd, b, pos)
			if err != nil {
				callback.Invoke(jsError(err))
				return
			}
			callback.Invoke(js.Null(), n)
		}()
		return nil
	}))
	jsfs.Set("read", js.FuncOf(func(_ js.Value, a []js.Value) any {
		fd, buffer, offset, length := a[0].Int(), a[1], a[2].Int(), a[3].Int()
		pos, callback := position(a[4]), a[5]
		if fd <= 2 {
			if ownRead.Type() == js.TypeFunction {
				ownRead.Invoke(a[0], a[1], a[2], a[3], a[4], a[5])
			} else {
				callback.Invoke(js.Null(), 0)
			}
			return nil
		}
		go func() {
			b := make([]byte, length)
			n, err := t.Read(fd, b, pos)
			if err != nil {
				callback.Invoke(jsError(err))
				return
			}
			js.CopyBytesToJS(buffer.Call("subarray", offset), b[:n])
			callback.Invoke(js.Null(), n)
		}()
		return nil
	}))

	op("open", func(a []js.Value) (any, error) { return t.Open(str(a[0]), flags(a[1].Int()), a[2].Int()) })
	op("close", func(a []js.Value) (any, error) { return nil, t.Close(a[0].Int()) })
	op("fsync", func(a []js.Value) (any, error) {
		if a[0].Int() <= 2 {
			return nil, nil
		}
		return nil, t.Sync(a[0].Int())
	})
	op("stat", func(a []js.Value) (any, error) { return statOf(t.Stat(str(a[0]))) })
	op("lstat", func(a []js.Value) (any, error) { return statOf(t.Stat(str(a[0]))) })
	op("fstat", func(a []js.Value) (any, error) { return statOf(t.Fstat(a[0].Int())) })
	op("readdir", func(a []js.Value) (any, error) {
		names, err := t.Readdir(str(a[0]))
		if err != nil {
			return nil, err
		}
		out := g.Get("Array").New(len(names))
		for i, n := range names {
			out.SetIndex(i, n)
		}
		return out, nil
	})
	op("mkdir", func(a []js.Value) (any, error) { return nil, t.Mkdir(str(a[0]), a[1].Int()) })
	op("rmdir", func(a []js.Value) (any, error) { return nil, t.Rmdir(str(a[0])) })
	op("unlink", func(a []js.Value) (any, error) { return nil, t.Unlink(str(a[0])) })
	op("rename", func(a []js.Value) (any, error) { return nil, t.Rename(str(a[0]), str(a[1])) })
	op("truncate", func(a []js.Value) (any, error) { return nil, t.Truncate(str(a[0]), int64(a[1].Float())) })
	op("ftruncate", func(a []js.Value) (any, error) { return nil, t.Ftruncate(a[0].Int(), int64(a[1].Float())) })
	op("chmod", func(a []js.Value) (any, error) { return nil, t.Chmod(str(a[0]), a[1].Int()) })
	op("fchmod", func(a []js.Value) (any, error) { return nil, t.Fchmod(a[0].Int(), a[1].Int()) })
	op("utimes", func(a []js.Value) (any, error) {
		return nil, t.Utimes(str(a[0]), time.UnixMilli(int64(a[2].Float()*1000)))
	})
	for _, none := range []string{"chown", "fchown", "lchown"} {
		op(none, func([]js.Value) (any, error) { return nil, nil })
	}
	for _, missing := range []string{"link", "symlink"} {
		op(missing, func([]js.Value) (any, error) { return nil, syscall.ENOSYS })
	}
	op("readlink", func([]js.Value) (any, error) { return nil, syscall.EINVAL }) // nothing here is a link

	process := g.Get("process")
	process.Set("cwd", js.FuncOf(func(js.Value, []js.Value) any { return cwd }))
	process.Set("chdir", js.FuncOf(func(_ js.Value, a []js.Value) any {
		cwd = str(a[0])
		return nil
	}))
	if g.Get("path").Truthy() {
		g.Get("path").Set("resolve", js.FuncOf(func(_ js.Value, a []js.Value) any {
			out := cwd
			for _, part := range a {
				if p := part.String(); path.IsAbs(p) {
					out = p
				} else {
					out = path.Join(out, p)
				}
			}
			return path.Clean(out)
		}))
	}
	return t
}

func statOf(i Info, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	mode := int(i.Mode) | syscall.S_IFREG
	if i.Dir {
		mode = int(i.Mode) | syscall.S_IFDIR
	}
	ms := float64(0)
	if !i.Mod.IsZero() {
		ms = float64(i.Mod.UnixMilli())
	}
	o := js.Global().Get("Object").New()
	for k, v := range map[string]any{
		"dev": 1, "ino": float64(i.Ino), "mode": mode, "nlink": 1, "uid": 0, "gid": 0, "rdev": 0,
		"size": float64(i.Size), "blksize": 4096, "blocks": float64((i.Size + 511) / 512),
		"atimeMs": ms, "mtimeMs": ms, "ctimeMs": ms,
	} {
		o.Set(k, v)
	}
	dir := i.Dir
	o.Set("isDirectory", js.FuncOf(func(js.Value, []js.Value) any { return dir }))
	return o, nil
}

var codes = map[syscall.Errno]string{
	syscall.ENOENT: "ENOENT", syscall.EEXIST: "EEXIST", syscall.ENOTDIR: "ENOTDIR", syscall.EISDIR: "EISDIR",
	syscall.ENOTEMPTY: "ENOTEMPTY", syscall.EBADF: "EBADF", syscall.EINVAL: "EINVAL", syscall.EACCES: "EACCES",
	syscall.EROFS: "EROFS", syscall.EFBIG: "EFBIG", syscall.ENOSYS: "ENOSYS", syscall.EBUSY: "EBUSY", syscall.EIO: "EIO",
}

func jsError(err error) js.Value {
	var e syscall.Errno
	code := "EIO"
	if errors.As(err, &e) {
		if c, ok := codes[e]; ok {
			code = c
		}
	}
	v := js.Global().Get("Error").New(err.Error())
	v.Set("code", code)
	return v
}

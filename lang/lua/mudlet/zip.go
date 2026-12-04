// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"archive/zip"
	"errors"
	"path"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// The zip global: Mudlet loads lua-zip (brimworks) and LuaGlobal.lua's unzip walks it. Ours has
// brimworks' shape (zip.open, archive:get_num_files, :stat(i), :open(i or name), :close; a file's
// :read(n) and :close) over vfs: archives are read through the same sandboxed paths as io.open,
// whole entries are decompressed in Go with their CRC checked and a size cap (vfs.ReadZipEntry).

const (
	zipArchiveType = "mudlet.zip"
	zipFileType    = "mudlet.zipfile"
)

type zipArchive struct {
	r      *zip.Reader
	closed bool
}

type zipFile struct {
	data   []byte
	pos    int
	err    error // a CRC or read error, reported by the first read
	closed bool
}

func (m *Layer) installZip() {
	L := m.L
	amt := L.NewTypeMetatable(zipArchiveType)
	am := L.NewTable()
	amt.RawSetString("__index", am)
	fmeta := L.NewTypeMetatable(zipFileType)
	fm := L.NewTable()
	fmeta.RawSetString("__index", fm)

	checkArchive := func(L *glua.LState) *zipArchive {
		ud := L.CheckUserData(1)
		a, ok := ud.Value.(*zipArchive)
		if !ok {
			L.ArgError(1, "zip archive expected")
		}
		if a.closed {
			L.RaiseError("zip archive is closed")
		}
		return a
	}
	// entry finds an entry by 1-based index or by name.
	entry := func(L *glua.LState, a *zipArchive, i int) (*zip.File, int) {
		switch v := L.Get(i).(type) {
		case glua.LNumber:
			n := int(v)
			if n < 1 || n > len(a.r.File) {
				return nil, 0
			}
			return a.r.File[n-1], n
		case glua.LString:
			for k, f := range a.r.File {
				if f.Name == string(v) {
					return f, k + 1
				}
			}
			return nil, 0
		}
		L.ArgError(i, "entry index or name expected")
		return nil, 0
	}
	am.RawSetString("get_num_files", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNumber(len(checkArchive(L).r.File)))
		return 1
	}))
	am.RawSetString("stat", L.NewFunction(func(L *glua.LState) int {
		a := checkArchive(L)
		f, i := entry(L, a, 2)
		if f == nil {
			L.Push(glua.LNil)
			L.Push(glua.LString("No such file"))
			return 2
		}
		t := L.NewTable()
		t.RawSetString("name", glua.LString(f.Name))
		t.RawSetString("index", glua.LNumber(i))
		t.RawSetString("crc", glua.LNumber(f.CRC32))
		t.RawSetString("size", glua.LNumber(f.UncompressedSize64))
		t.RawSetString("comp_size", glua.LNumber(f.CompressedSize64))
		t.RawSetString("comp_method", glua.LNumber(f.Method))
		t.RawSetString("mtime", glua.LNumber(f.Modified.Unix()))
		L.Push(t)
		return 1
	}))
	am.RawSetString("open", L.NewFunction(func(L *glua.LState) int {
		a := checkArchive(L)
		f, _ := entry(L, a, 2)
		if f == nil {
			L.Push(glua.LNil)
			L.Push(glua.LString("No such file"))
			return 2
		}
		data, err := vfs.ReadZipEntry(f, 0)
		zf := &zipFile{data: data, err: err}
		if errors.Is(err, zip.ErrChecksum) {
			zf.err = errCRC
		}
		ud := L.NewUserData()
		ud.Value = zf
		L.SetMetatable(ud, L.GetTypeMetatable(zipFileType))
		L.Push(ud)
		return 1
	}))
	am.RawSetString("close", L.NewFunction(func(L *glua.LState) int {
		ud := L.CheckUserData(1)
		if a, ok := ud.Value.(*zipArchive); ok {
			a.closed = true
		}
		L.Push(glua.LTrue)
		return 1
	}))
	checkZipFile := func(L *glua.LState) *zipFile {
		ud := L.CheckUserData(1)
		f, ok := ud.Value.(*zipFile)
		if !ok {
			L.ArgError(1, "zip file expected")
		}
		return f
	}
	fm.RawSetString("read", L.NewFunction(func(L *glua.LState) int {
		f := checkZipFile(L)
		if f.closed {
			L.RaiseError("zip file is closed")
		}
		if f.err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(f.err.Error()))
			return 2
		}
		n := len(f.data) - f.pos
		switch v := L.Get(2).(type) {
		case glua.LNumber:
			n = min(n, max(int(v), 0))
		case glua.LString:
			if !strings.HasPrefix(strings.TrimPrefix(string(v), "*"), "a") {
				L.ArgError(2, "invalid format")
			}
		}
		if f.pos >= len(f.data) && n == 0 {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(glua.LString(f.data[f.pos : f.pos+n]))
		f.pos += n
		return 1
	}))
	fm.RawSetString("close", L.NewFunction(func(L *glua.LState) int {
		checkZipFile(L).closed = true
		L.Push(glua.LTrue)
		return 1
	}))

	zt := L.NewTable()
	zt.RawSetString("open", L.NewFunction(func(L *glua.LState) int {
		p := L.CheckString(1)
		f, rel, err := m.resolve(p)
		var r *zip.Reader
		if err == nil {
			r, err = vfs.OpenZip(f, rel)
		}
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(errText(p, err)))
			return 2
		}
		ud := L.NewUserData()
		ud.Value = &zipArchive{r: r}
		L.SetMetatable(ud, L.GetTypeMetatable(zipArchiveType))
		L.Push(ud)
		return 1
	}))
	m.env.RawSetString("zip", zt)

	// unzipAsync(zip, dest): extracts on the loop, reports with sysUnzipDone or sysUnzipError
	// raised afterwards (Mudlet does it on a worker thread; the call answers true either way).
	m.fn("unzipAsync", func(L *glua.LState) int {
		if _, ok := L.Get(1).(glua.LString); !ok {
			L.RaiseError("unzipAsync: bad argument #1 type (zip location as string expected, got %s!)", L.Get(1).Type().String())
		}
		if _, ok := L.Get(2).(glua.LString); !ok {
			L.RaiseError("unzipAsync: bad argument #2 type (extract location as string expected, got %s!)", L.Get(2).Type().String())
		}
		src, dst := L.ToString(1), strings.ReplaceAll(L.ToString(2), "\\", "/")
		if !strings.HasSuffix(dst, "/") {
			dst += "/"
		}
		to, drel, err := m.resolveW(dst)
		if err == nil {
			err = vfsMkdirAll(to, drel)
		}
		if err != nil {
			return warn(L, false, "couldn't create output directory to put the extracted files into")
		}
		event := "sysUnzipDone"
		if from, srel, err := m.resolve(src); err != nil || vfs.ExtractZip(from, srel, to, drel) != nil {
			event = "sysUnzipError"
		}
		gen := m.gen
		m.r.Host().Schedule(0, func() {
			if m.gen == gen {
				m.raise(m.opts.World, event, glua.LString(src), glua.LString(dst))
			}
		})
		return pushTrue(L)
	})
}

var errCRC = &crcError{}

type crcError struct{}

func (*crcError) Error() string { return "CRC error" }

// vfsMkdirAll makes a folder and its parents.
func vfsMkdirAll(f vfs.FS, name string) error {
	name = path.Clean(name)
	if name == "." || name == "" {
		return nil
	}
	if st, err := f.Stat(name); err == nil && st.IsDir() {
		return nil
	}
	if err := vfsMkdirAll(f, path.Dir(name)); err != nil {
		return err
	}
	return f.Mkdir(name)
}

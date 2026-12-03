// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"bytes"
	"errors"
	"io/fs"
	"path"
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// Files: Mudlet scripts reach files only through the world's vfs area (07-lua-mudlet.md, "The
// virtual home"): /profile is Options.Home, /mudlet-lua the library folder (read-only), a
// relative path is relative to /profile. Anything else is refused. Calls run synchronously on
// the loop in phase 1 (the design moves them to a worker while the coroutine yields).

// transPrefix is where Mudlet's Lua translations appear (the library's translations/ folder).
const transPrefix = "/translations"

var errOutside = errors.New("path outside the Mudlet home (" + HomeDir + ")")

// resolve finds a path for reading; resolveW for writing. A package's scripts are held to their
// own folder unless the player granted more (checkAccess).
func (m *Layer) resolve(p string) (vfs.FS, string, error) { return m.resolveFor(p, false) }

func (m *Layer) resolveW(p string) (vfs.FS, string, error) { return m.resolveFor(p, true) }

func (m *Layer) resolveFor(p string, write bool) (vfs.FS, string, error) {
	p = strings.ReplaceAll(p, "\\", "/")
	if !strings.HasPrefix(p, "/") {
		p = HomeDir + "/" + p
	}
	p = path.Clean(p)
	if f, rel, ok := m.pkgDatabase(p); ok {
		return f, rel, nil // a package's databases: its own namespace (luasql.go)
	}
	if err := m.checkAccess(p, write); err != nil {
		return nil, "", err
	}
	if f, rel, ok := m.pkgMount(p); ok {
		return f, rel, nil
	}
	switch {
	case p == HomeDir || strings.HasPrefix(p, HomeDir+"/"):
		if m.opts.Home == nil {
			return nil, "", errors.New("this world has no Mudlet file area")
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, HomeDir), "/")
		if rel == "" {
			rel = "."
		}
		return m.opts.Home, rel, nil
	case p == libPrefix || strings.HasPrefix(p, libPrefix+"/"):
		if m.lib == nil {
			return nil, "", ErrNotInstalled
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, libPrefix), "/")
		if rel == "" {
			rel = "."
		}
		return m.lib, rel, nil
	case p == transPrefix || strings.HasPrefix(p, transPrefix+"/"):
		// Mudlet's translations (loadTranslations looks for ../translations/lua beside its Lua
		// folder): the library's translations folder, read-only
		if m.lib == nil {
			return nil, "", ErrNotInstalled
		}
		return m.lib, strings.TrimPrefix(p, "/"), nil
	}
	return nil, "", errOutside
}

func (m *Layer) readFile(p string) ([]byte, error) {
	f, rel, err := m.resolve(p)
	if err != nil {
		return nil, err
	}
	return f.ReadFile(rel)
}

func errText(p string, err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return p + ": No such file or directory"
	case errors.Is(err, vfs.ErrReadOnly):
		return p + ": Read-only file system"
	}
	return p + ": " + err.Error()
}

// luaFile is an io file opened on the vfs: read whole, written back on flush/close.
type luaFile struct {
	fs     vfs.FS
	rel    string
	data   []byte
	pos    int
	write  bool
	read   bool
	dirty  bool
	closed bool
}

const fileType = "mudlet.file"

func (m *Layer) installFiles() {
	L, env := m.L, m.env
	mt := L.NewTypeMetatable(fileType)
	methods := L.NewTable()
	mt.RawSetString("__index", methods)
	mt.RawSetString("__tostring", L.NewFunction(func(L *glua.LState) int {
		f := checkFile(L, 1)
		if f.closed {
			L.Push(glua.LString("file (closed)"))
		} else {
			L.Push(glua.LString("file (" + f.rel + ")"))
		}
		return 1
	}))
	method := func(name string, fn glua.LGFunction) { methods.RawSetString(name, L.NewFunction(fn)) }
	method("read", func(L *glua.LState) int { return fileRead(L, checkOpen(L, 1), 2) })
	method("write", func(L *glua.LState) int {
		f := checkOpen(L, 1)
		if !f.write {
			L.Push(glua.LNil)
			L.Push(glua.LString("Bad file descriptor"))
			return 2
		}
		for i := 2; i <= L.GetTop(); i++ {
			s := L.CheckString(i)
			if f.pos > len(f.data) {
				f.pos = len(f.data)
			}
			n := copy(f.data[f.pos:], s)
			f.data = append(f.data, s[n:]...)
			f.pos += len(s)
			f.dirty = true
		}
		L.Push(L.Get(1))
		return 1
	})
	method("lines", func(L *glua.LState) int {
		f := checkOpen(L, 1)
		L.Push(L.NewFunction(func(L *glua.LState) int {
			return fileRead(L, f, 0)
		}))
		return 1
	})
	method("seek", func(L *glua.LState) int {
		f := checkOpen(L, 1)
		whence, off := L.OptString(2, "cur"), L.OptInt(3, 0)
		switch whence {
		case "set":
			f.pos = off
		case "end":
			f.pos = len(f.data) + off
		default:
			f.pos += off
		}
		f.pos = max(0, f.pos)
		L.Push(glua.LNumber(f.pos))
		return 1
	})
	method("flush", func(L *glua.LState) int {
		f := checkOpen(L, 1)
		if err := f.flush(); err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(L.Get(1))
		return 1
	})
	method("setvbuf", func(L *glua.LState) int { L.Push(glua.LTrue); return 1 })
	method("close", func(L *glua.LState) int {
		f := checkOpen(L, 1)
		err := f.flush()
		f.closed = true
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(glua.LTrue)
		return 1
	})

	io := L.NewTable()
	open := func(L *glua.LState, p, mode string) (*glua.LUserData, string) {
		f, rel, err := m.resolveFor(p, strings.ContainsAny(mode, "wa+"))
		if err != nil {
			return nil, errText(p, err)
		}
		lf := &luaFile{fs: f, rel: rel}
		mode = strings.ReplaceAll(mode, "b", "")
		switch mode {
		case "r", "r+":
			data, err := f.ReadFile(rel)
			if err != nil {
				return nil, errText(p, err)
			}
			lf.data, lf.read, lf.write = data, true, mode == "r+"
		case "w", "w+":
			lf.write, lf.read, lf.dirty = true, mode == "w+", true
		case "a", "a+":
			data, err := f.ReadFile(rel)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, errText(p, err)
			}
			lf.data, lf.pos, lf.write, lf.read, lf.dirty = data, len(data), true, mode == "a+", true
		default:
			L.ArgError(2, "invalid mode '"+mode+"'")
		}
		if lf.write && lf.dirty {
			if err := lf.flush(); err != nil { // create or truncate now, as C's fopen does
				return nil, errText(p, err)
			}
		}
		ud := L.NewUserData()
		ud.Value = lf
		L.SetMetatable(ud, mt)
		return ud, ""
	}
	io.RawSetString("open", L.NewFunction(func(L *glua.LState) int {
		ud, e := open(L, L.CheckString(1), L.OptString(2, "r"))
		if ud == nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(e))
			L.Push(glua.LNumber(2))
			return 3
		}
		L.Push(ud)
		return 1
	}))
	io.RawSetString("lines", L.NewFunction(func(L *glua.LState) int {
		if L.GetTop() == 0 {
			L.RaiseError("io.lines: reading standard input is not available")
		}
		p := L.CheckString(1)
		ud, e := open(L, p, "r")
		if ud == nil {
			L.RaiseError("%s", e)
		}
		f := ud.Value.(*luaFile)
		L.Push(L.NewFunction(func(L *glua.LState) int { return fileRead(L, f, 0) }))
		return 1
	}))
	io.RawSetString("close", L.NewFunction(func(L *glua.LState) int {
		f := checkOpen(L, 1)
		err := f.flush()
		f.closed = true
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(glua.LTrue)
		return 1
	}))
	io.RawSetString("type", L.NewFunction(func(L *glua.LState) int {
		ud, ok := L.Get(1).(*glua.LUserData)
		if !ok {
			L.Push(glua.LNil)
			return 1
		}
		f, ok := ud.Value.(*luaFile)
		switch {
		case !ok:
			L.Push(glua.LNil)
		case f.closed:
			L.Push(glua.LString("closed file"))
		default:
			L.Push(glua.LString("file"))
		}
		return 1
	}))
	io.RawSetString("write", L.NewFunction(func(L *glua.LState) int {
		var b strings.Builder
		for i := 1; i <= L.GetTop(); i++ {
			b.WriteString(L.CheckString(i))
		}
		m.echoMain(b.String())
		return 0
	}))
	for _, k := range []string{"popen", "input", "output", "read", "tmpfile"} {
		name := "io." + k
		io.RawSetString(k, L.NewFunction(func(L *glua.LState) int {
			L.RaiseError("%s is not available in WaypointMU (files only through io.open under %s)", name, HomeDir)
			return 0
		}))
	}
	env.RawSetString("io", io)

	osT, _ := env.RawGetString("os").(*glua.LTable)
	if osT != nil {
		osT.RawSetString("remove", L.NewFunction(func(L *glua.LState) int {
			p := L.CheckString(1)
			f, rel, err := m.resolveW(p)
			if err == nil {
				err = f.Remove(rel)
			}
			return okOrErr(L, p, err)
		}))
		osT.RawSetString("rename", L.NewFunction(func(L *glua.LState) int {
			a, b := L.CheckString(1), L.CheckString(2)
			fa, ra, err := m.resolveW(a)
			if err == nil {
				var fb vfs.FS
				var rb string
				if fb, rb, err = m.resolveW(b); err == nil {
					if fa != fb {
						err = vfs.ErrCrossMount
					} else {
						err = fa.Rename(ra, rb)
					}
				}
			}
			return okOrErr(L, a, err)
		}))
	}

	lfs := L.NewTable()
	attrs := func(L *glua.LState) int {
		p := L.CheckString(1)
		f, rel, err := m.resolve(p)
		var st fs.FileInfo
		if err == nil {
			st, err = f.Stat(rel)
		}
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(errText(p, err)))
			L.Push(glua.LNumber(2))
			return 3
		}
		t := L.NewTable()
		mode := "file"
		if st.IsDir() {
			mode = "directory"
		}
		t.RawSetString("mode", glua.LString(mode))
		t.RawSetString("size", glua.LNumber(st.Size()))
		mod := glua.LNumber(st.ModTime().Unix())
		t.RawSetString("modification", mod)
		t.RawSetString("access", mod)
		t.RawSetString("change", mod)
		t.RawSetString("permissions", glua.LString(st.Mode().Perm().String()[1:]))
		if L.GetTop() >= 2 {
			L.Push(t.RawGetString(L.CheckString(2)))
			return 1
		}
		L.Push(t)
		return 1
	}
	lfs.RawSetString("attributes", L.NewFunction(attrs))
	lfs.RawSetString("symlinkattributes", L.NewFunction(attrs))
	lfs.RawSetString("currentdir", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LString(HomeDir))
		return 1
	}))
	lfs.RawSetString("mkdir", L.NewFunction(func(L *glua.LState) int {
		p := L.CheckString(1)
		f, rel, err := m.resolveW(p)
		if err == nil {
			err = f.Mkdir(rel)
		}
		return okOrErr(L, p, err)
	}))
	lfs.RawSetString("rmdir", L.NewFunction(func(L *glua.LState) int {
		p := L.CheckString(1)
		f, rel, err := m.resolveW(p)
		if err == nil {
			err = f.Remove(rel)
		}
		return okOrErr(L, p, err)
	}))
	lfs.RawSetString("touch", L.NewFunction(func(L *glua.LState) int {
		p := L.CheckString(1)
		f, rel, err := m.resolveW(p)
		if err == nil {
			if _, serr := f.Stat(rel); serr != nil {
				err = f.WriteFile(rel, nil)
			} else {
				err = f.Append(rel, nil)
			}
		}
		return okOrErr(L, p, err)
	}))
	lfs.RawSetString("dir", L.NewFunction(func(L *glua.LState) int {
		p := L.CheckString(1)
		f, rel, err := m.resolve(p)
		var ents []fs.DirEntry
		if err == nil {
			ents, err = f.ReadDir(rel)
		}
		if err != nil {
			L.RaiseError("cannot open %s", errText(p, err))
		}
		d := &lfsDir{names: []string{".", ".."}}
		for _, e := range ents {
			d.names = append(d.names, e.Name())
		}
		// lfs.dir returns its iterator and the directory object (dir:next(), dir:close())
		ud := L.NewUserData()
		ud.Value = d
		L.SetMetatable(ud, L.GetTypeMetatable(lfsDirType))
		L.Push(L.NewFunction(lfsDirNext))
		L.Push(ud)
		return 2
	}))
	dmt := L.NewTypeMetatable(lfsDirType)
	dm := L.NewTable()
	dmt.RawSetString("__index", dm)
	dm.RawSetString("next", L.NewFunction(lfsDirNext))
	dm.RawSetString("close", L.NewFunction(func(L *glua.LState) int {
		checkDir(L).closed = true
		return 0
	}))
	for _, k := range []string{"chdir", "lock_dir", "lock", "unlock", "link", "setmode"} {
		name := "lfs." + k
		lfs.RawSetString(k, L.NewFunction(func(L *glua.LState) int {
			L.Push(glua.LNil)
			L.Push(glua.LString(name + " is not available in WaypointMU"))
			return 2
		}))
	}
	env.RawSetString("lfs", lfs)

	m.fn("dofile", func(L *glua.LState) int {
		p := L.CheckString(1)
		src, err := m.readFile(p)
		if err != nil {
			L.RaiseError("cannot open %s", errText(p, err))
		}
		fn, lerr := lua.Load(L, bytes.NewReader(src), "@"+p)
		if lerr != nil {
			L.RaiseError("%s", lerr.Error())
		}
		fn.Env = m.env
		top := L.GetTop()
		L.Push(fn)
		L.Call(0, glua.MultRet)
		return L.GetTop() - top
	})
	m.fn("loadfile", func(L *glua.LState) int {
		p := L.CheckString(1)
		src, err := m.readFile(p)
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString("cannot open " + errText(p, err)))
			return 2
		}
		fn, lerr := lua.Load(L, bytes.NewReader(src), "@"+p)
		if lerr != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(lerr.Error()))
			return 2
		}
		fn.Env = m.env
		L.Push(fn)
		return 1
	})
}

func okOrErr(L *glua.LState, p string, err error) int {
	if err != nil {
		L.Push(glua.LNil)
		L.Push(glua.LString(errText(p, err)))
		return 2
	}
	L.Push(glua.LTrue)
	return 1
}

func checkFile(L *glua.LState, i int) *luaFile {
	ud := L.CheckUserData(i)
	f, ok := ud.Value.(*luaFile)
	if !ok {
		L.ArgError(i, "file expected")
	}
	return f
}

func checkOpen(L *glua.LState, i int) *luaFile {
	f := checkFile(L, i)
	if f.closed {
		L.RaiseError("attempt to use a closed file")
	}
	return f
}

func (f *luaFile) flush() error {
	if !f.write || !f.dirty {
		return nil
	}
	f.dirty = false
	return f.fs.WriteFile(f.rel, f.data)
}

// fileRead implements file:read with formats from argument first ("*l" when none).
func fileRead(L *glua.LState, f *luaFile, first int) int {
	if f.closed {
		L.RaiseError("file is already closed")
	}
	formats := []glua.LValue{glua.LString("*l")}
	if first > 0 && L.GetTop() >= first {
		formats = formats[:0]
		for i := first; i <= L.GetTop(); i++ {
			formats = append(formats, L.Get(i))
		}
	}
	n := 0
	for _, fm := range formats {
		rest := f.data[min(f.pos, len(f.data)):]
		if num, ok := fm.(glua.LNumber); ok {
			k := int(num)
			if len(rest) == 0 && k > 0 {
				L.Push(glua.LNil)
				return n + 1
			}
			k = min(k, len(rest))
			L.Push(glua.LString(rest[:k]))
			f.pos += k
			n++
			continue
		}
		// Lua 5.1 reads only the first letter after "*" ("*all" is "*a")
		kind := strings.TrimPrefix(fm.String(), "*")
		if kind != "" {
			kind = kind[:1]
		}
		switch kind {
		case "a":
			L.Push(glua.LString(rest))
			f.pos = len(f.data)
		case "l", "L":
			if len(rest) == 0 {
				L.Push(glua.LNil)
				return n + 1
			}
			i := bytes.IndexByte(rest, '\n')
			line := rest
			adv := len(rest)
			if i >= 0 {
				line, adv = rest[:i], i+1
				if kind == "L" {
					line = rest[:i+1]
				}
			}
			L.Push(glua.LString(line))
			f.pos += adv
		case "n":
			s := strings.TrimLeft(string(rest), " \t\r\n")
			skipped := len(rest) - len(s)
			j := 0
			for j < len(s) && strings.ContainsRune("+-0123456789.eExX", rune(s[j])) {
				j++
			}
			v, err := strconv.ParseFloat(s[:j], 64)
			if err != nil {
				L.Push(glua.LNil)
				return n + 1
			}
			f.pos += skipped + j
			L.Push(glua.LNumber(v))
		default:
			L.ArgError(first, "invalid format")
		}
		n++
	}
	return n
}

const lfsDirType = "directory metatable"

// lfsDir is the directory object of lfs.dir.
type lfsDir struct {
	names  []string
	i      int
	closed bool
}

func checkDir(L *glua.LState) *lfsDir {
	ud, ok := L.Get(1).(*glua.LUserData)
	var d *lfsDir
	if ok {
		d, ok = ud.Value.(*lfsDir)
	}
	if !ok {
		L.ArgError(1, "directory metatable expected, got "+L.Get(1).Type().String())
	}
	return d
}

// lfsDirNext is the iterator (called with the directory object) and dir:next().
func lfsDirNext(L *glua.LState) int {
	d := checkDir(L)
	if d.closed {
		L.RaiseError("calling 'next' on bad self (closed directory)")
	}
	if d.i >= len(d.names) {
		d.closed = true
		L.Push(glua.LNil)
		return 1
	}
	d.i++
	L.Push(glua.LString(d.names[d.i-1]))
	return 1
}

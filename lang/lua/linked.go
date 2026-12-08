// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// Linked packages (gmcpkg part III 7.8): require("@<id>") calls the running entry of a linked
// package, which runs there with its rights, and require("@<id>/<path>") runs a copy of one of
// its modules here, with this package's. Only data crosses a call.

import (
	"maps"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
)

// Linked is what a package's code reaches of the packages it is linked to (mpkg.Linked).
type Linked interface {
	Exports(id string) ([]string, error)
	Call(id, name string, args []any) (any, error)
	Module(id, path string) ([]byte, error)
}

const startExport = "start"

// exported are the functions a package gives to packages linked to it: those of the table its
// entry returned, else the Lua functions the entry made global. Never start, and never a
// function every environment has (require, loadstring and the rest).
func (r *Runtime) exported(owner string) map[string]*glua.LFunction {
	sp, so := r.std[owner], r.envs[owner]
	if r.closed || sp == nil || so == nil {
		return nil
	}
	out := map[string]*glua.LFunction{}
	collect := func(t *glua.LTable, global bool) {
		t.ForEach(func(k, v glua.LValue) {
			name, ok := k.(glua.LString)
			f, isf := v.(*glua.LFunction)
			if ok && isf && string(name) != startExport && !(global && (f.IsG || sp.builtin[f])) {
				out[string(name)] = f
			}
		})
	}
	if sp.exports != nil {
		collect(sp.exports, false)
	}
	if len(out) == 0 {
		collect(so.env, true)
	}
	return out
}

// ExportNames names what a running package of the standard gives to packages linked to it;
// ErrClosed when it does not run.
func (r *Runtime) ExportNames(owner string) ([]string, error) {
	if r.closed || r.std[owner] == nil || r.envs[owner] == nil {
		return nil, ErrClosed
	}
	return slices.Sorted(maps.Keys(r.exported(owner))), nil
}

// CallLinked is CallExport for a linked package: only what ExportNames lists, with data only in
// and out.
func (r *Runtime) CallLinked(owner, world, name string, args []any) (any, error) {
	f := r.exported(owner)[name]
	if f == nil {
		return nil, ErrNoExport
	}
	in := make([]glua.LValue, len(args))
	for i, a := range args {
		in[i] = toLua(r.L, a)
	}
	v, err := r.call(r.opts.Limits.Handler, owner, world, true, f, 1, in...)
	if err != nil {
		return nil, err
	}
	return fromLua(v)
}

// requireLinked is require of a name beginning "@".
func (r *Runtime) requireLinked(L *glua.LState, so *scriptEnv, name string) int {
	sp := r.std[so.name]
	id, path, ok := gmcpkg.ParseLinkedName(name)
	if !ok {
		L.RaiseError("require: invalid module name %q", name)
	}
	if sp == nil || sp.Linked == nil {
		L.RaiseError("require %q: this package is linked to nothing", name)
	}
	if v, ok := so.modules[name]; ok {
		L.Push(v)
		return 1
	}
	var ret glua.LValue
	if path == "" {
		ret = r.linkedEntry(L, sp, id)
	} else {
		ret = r.linkedModule(L, so, sp, id, path)
	}
	so.modules[name] = ret
	L.Push(ret)
	return 1
}

// linkedEntry is the table of the functions of a linked package's running entry.
func (r *Runtime) linkedEntry(L *glua.LState, sp *stdPkg, id string) glua.LValue {
	names, err := sp.Linked.Exports(id)
	if err != nil {
		L.RaiseError("require %q: %s", "@"+id, err.Error())
	}
	t := L.CreateTable(0, len(names))
	for _, name := range names {
		if name == startExport {
			continue
		}
		t.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			var args []any
			for i := self(L, t) + 1; i <= L.GetTop(); i++ {
				v, err := fromLua(L.Get(i))
				if err != nil {
					L.RaiseError("%s.%s: only data passes between packages: %s", id, name, err.Error())
				}
				args = append(args, v)
			}
			v, err := sp.Linked.Call(id, name, args)
			if err != nil {
				L.RaiseError("%s", err.Error())
			}
			L.Push(toLua(L, v))
			return 1
		}))
	}
	return t
}

// linkedModule runs a copy of a module of a linked package here. Its globals are its own over
// this package's; its require finds the other package's files, and this one's libraries.
func (r *Runtime) linkedModule(L *glua.LState, so *scriptEnv, sp *stdPkg, id, path string) glua.LValue {
	env := L.CreateTable(0, 4)
	meta := L.CreateTable(0, 1)
	meta.RawSetString("__index", so.env)
	L.SetMetatable(env, meta)
	var load func(L *glua.LState, key, path string) glua.LValue
	run := func(L *glua.LState, key, chunk string, src []byte) glua.LValue {
		if strings.HasPrefix(string(src), "\x1b") {
			L.RaiseError("require: binary chunk refused")
		}
		if so.loading[key] {
			L.RaiseError("require: circular dependency on %q", chunk)
		}
		fn, err := Load(L, strings.NewReader(string(src)), "@"+chunk)
		if err != nil {
			L.RaiseError("require %q: %s", chunk, err.Error())
		}
		fn.Env = env
		so.loading[key] = true
		defer delete(so.loading, key)
		L.Push(fn)
		L.Push(glua.LString(chunk))
		L.Call(1, 1)
		ret := L.Get(-1)
		L.Pop(1)
		if ret == glua.LNil {
			ret = glua.LTrue
		}
		so.modules[key] = ret
		return ret
	}
	load = func(L *glua.LState, key, path string) glua.LValue {
		src, err := sp.Linked.Module(id, path)
		if err != nil {
			L.RaiseError("require %q: %s", "@"+id+"/"+path, err.Error())
		}
		return run(L, key, id+"/"+path, src)
	}
	env.RawSetString("require", L.NewFunction(func(L *glua.LState) int {
		name := L.CheckString(1)
		if strings.HasPrefix(name, "@") {
			return r.requireLinked(L, so, name)
		}
		if !moduleName.MatchString(name) || strings.Contains(name, "..") {
			L.RaiseError("require: invalid module name %q", name)
		}
		if stdlib.Is(name) {
			return r.requireFn(so)(L) // one cairn to a package, never the linked package's file
		}
		rel := strings.ReplaceAll(name, ".", "/")
		key := "@" + id + "/" + rel
		if v, ok := so.modules[key]; ok {
			L.Push(v)
			return 1
		}
		if _, err := sp.Linked.Module(id, rel); err == nil {
			L.Push(load(L, key, rel))
			return 1
		}
		if sp.Libraries != nil {
			if src, err := sp.Libraries(name); err == nil {
				L.Push(run(L, key, name, src))
				return 1
			}
		}
		L.RaiseError("module %q is not in %s or a library this package declares", name, id)
		return 0
	}))
	return load(L, "@"+id+"/"+path, path)
}

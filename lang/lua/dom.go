// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// dom.go binds the global "dom" (abi/dom.go, ui/dom): dom.lua makes the document and node
// objects over the same Go operations JavaScript's use.

import (
	_ "embed"
	"encoding/json"
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
)

//go:embed dom.lua
var domSource string

func init() {
	luaAdapters["dom._call"] = func(*Runtime, *scriptEnv, *abi.Entry) glua.LGFunction { return nil }
	luaAdapters["dom.create"] = func(r *Runtime, so *scriptEnv, e *abi.Entry) glua.LGFunction {
		var create glua.LValue // made on first use
		return func(L *glua.LState) int {
			if create == nil {
				create = r.domModule(L, so, e)
			}
			markup, options := L.Get(1), L.Get(2)
			L.Push(create)
			L.Push(markup)
			L.Push(options)
			L.Call(2, 1)
			return 1
		}
	}
}

func (r *Runtime) domModule(L *glua.LState, so *scriptEnv, e *abi.Entry) glua.LValue {
	fn, err := Load(L, strings.NewReader(domSource), "=dom")
	if err != nil {
		L.RaiseError("dom: %s", err.Error())
	}
	env := L.NewTable()
	for n, v := range r.base {
		env.RawSetString(n, v)
	}
	fn.Env = env
	args := func(L *glua.LState, n, depth int) abi.Args {
		a := make(abi.Args, n)
		for i := range a {
			v, err := r.plainValue(so, L.Get(i+1), depth)
			if err != nil {
				L.ArgError(i+1, err.Error())
			}
			a[i] = v
		}
		return a
	}
	L.Push(fn)
	L.Push(L.NewFunction(func(L *glua.LState) int { // create
		v, err := abi.Invoke(luaCtx{r, so}, e, args(L, L.GetTop(), 0))
		if err != nil {
			L.RaiseError("dom.create: %s", err.Error())
		}
		L.Push(toLua(L, v))
		return 1
	}))
	L.Push(L.NewFunction(func(L *glua.LState) int { // one operation
		v, err := abi.DomCall(luaCtx{r, so}, args(L, 4, 0))
		if err != nil {
			L.RaiseError("dom: %s", err.Error())
		}
		b, err := json.Marshal(v)
		if err != nil {
			L.RaiseError("dom: %s", err.Error())
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			L.RaiseError("dom: %s", err.Error())
		}
		L.Push(r.argValue(so, out))
		return 1
	}))
	L.Push(L.NewFunction(func(L *glua.LState) int { // wpmu.ui._raw.callback
		var f glua.LValue = glua.LNil
		if t, ok := so.env.RawGetString("wpmu").(*glua.LTable); ok {
			if t, ok = t.RawGetString("ui").(*glua.LTable); ok {
				if t, ok = t.RawGetString("_raw").(*glua.LTable); ok {
					f = t.RawGetString("callback")
				}
			}
		}
		L.Push(f)
		L.Push(L.Get(1))
		L.Call(1, 1)
		return 1
	}))
	L.Push(L.NewFunction(func(L *glua.LState) int { // a listener failed
		r.logf(LogError, so.name, "dom listener: %s", L.CheckString(1))
		return 0
	}))
	L.Call(4, 1)
	v := L.Get(-1)
	L.Pop(1)
	return v
}

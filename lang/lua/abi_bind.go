// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// abi_bind.go binds the language-neutral table (package abi) to the Lua engine: ONE loop over the
// table, no per-call registration. Each entry becomes a function at its path under wpmu (the same
// name as in JS). The adapter converts Lua values to plain values (a function becomes an abi.Func
// that runs in this script's scope), checks the entry's capabilities, runs the single handler and
// converts the result back. Lua conventions: an error is nil and a message; a call with no result
// returns true; a call with Effects does nothing (returns false) while lines are replayed; an
// async entry returns its value at once.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
)

type luaCtx struct {
	r  *Runtime
	so *scriptEnv
}

func (c luaCtx) Check(capability string) error {
	p := gmcpkg.EnginePermission(capability)
	if c.r.may(c.so, p) {
		return nil
	}
	return fmt.Errorf("%w: %v", abi.ErrPermission, c.r.refusal(c.so, p))
}
func (c luaCtx) World() string          { return c.r.cur.world }
func (c luaCtx) ClientLevel() bool      { return false } // Lua is one state per world: no client-level script
func (c luaCtx) ScriptsOff(string) bool { return false }
func (c luaCtx) Front() string          { return c.r.opts.Front }
func (c luaCtx) Version() string        { return "" }
func (c luaCtx) Live() bool             { return c.r.cur.live }
func (c luaCtx) Hosts() abi.Hosts       { return abi.Hosts{Widgets: c.r.opts.Widgets} }

type luaFunc struct {
	r  *Runtime
	so *scriptEnv
	fn *glua.LFunction
}

func (f luaFunc) Call(args ...any) (any, error) {
	lv := make([]glua.LValue, len(args))
	for i, a := range args {
		lv[i] = toLua(f.r.L, a)
	}
	v, err := f.r.Call(CallHandler, f.so.name, f.r.cur.world, f.fn, lv...)
	if err != nil || v == nil || v == glua.LNil {
		return nil, err
	}
	return fromLua(v)
}

// plainValue converts a Lua value to a plain one; a function becomes an abi.Func.
func (r *Runtime) plainValue(so *scriptEnv, v glua.LValue, depth int) (any, error) {
	if depth > maxConvDepth {
		return nil, fmt.Errorf("value nested too deeply (cycle?)")
	}
	switch x := v.(type) {
	case *glua.LFunction:
		return luaFunc{r, so, x}, nil
	case *glua.LTable:
		hasFn := false
		x.ForEach(func(_, e glua.LValue) {
			switch e.(type) {
			case *glua.LFunction, *glua.LTable:
				hasFn = true
			}
		})
		if !hasFn {
			return fromLuaD(x, depth)
		}
		n := x.Len()
		count := 0
		x.ForEach(func(_, _ glua.LValue) { count++ })
		if n > 0 && count == n {
			arr := make([]any, 0, n)
			for i := 1; i <= n; i++ {
				e, err := r.plainValue(so, x.RawGetInt(i), depth+1)
				if err != nil {
					return nil, err
				}
				arr = append(arr, e)
			}
			return arr, nil
		}
		obj := make(map[string]any, count)
		var ferr error
		x.ForEach(func(k, e glua.LValue) {
			if ferr != nil {
				return
			}
			p, err := r.plainValue(so, e, depth+1)
			if err != nil {
				ferr = err
				return
			}
			obj[k.String()] = p
		})
		return obj, ferr
	}
	return fromLuaD(v, depth)
}

// plainResult makes a handler's result a plain value for toLua (structs go through JSON).
func plainResult(v any) any {
	switch v.(type) {
	case nil, bool, float64, string, []any, map[string]any:
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

func (r *Runtime) bindEntry(L *glua.LState, so *scriptEnv, e *abi.Entry) glua.LGFunction {
	return func(L *glua.LState) int {
		fail := func(err error) int {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		c := luaCtx{r, so}
		if e.Effects && !c.Live() {
			L.Push(glua.LFalse)
			return 1
		}
		for _, cap := range e.Needs {
			if err := c.Check(cap); err != nil {
				return fail(err)
			}
		}
		a := make(abi.Args, L.GetTop())
		for i := range a {
			p, err := r.plainValue(so, L.Get(i+1), 0)
			if err != nil {
				L.ArgError(i+1, err.Error())
			}
			a[i] = p
		}
		v, err := e.Handler(c, a)
		if err != nil {
			return fail(err)
		}
		if e.Result == "" {
			L.Push(glua.LTrue)
			return 1
		}
		L.Push(toLua(L, plainResult(v)))
		return 1
	}
}

// bindABI puts every entry of the table at its path under the wpmu table sq.
func (r *Runtime) bindABI(L *glua.LState, so *scriptEnv, sq *glua.LTable) {
	for _, e := range abi.Table() {
		parts := strings.Split(e.Path, ".")
		t := sq
		for _, p := range parts[:len(parts)-1] {
			next, ok := t.RawGetString(p).(*glua.LTable)
			if !ok {
				next = L.CreateTable(0, 4)
				t.RawSetString(p, next)
			}
			t = next
		}
		t.RawSetString(parts[len(parts)-1], L.NewFunction(r.bindEntry(L, so, e)))
	}
}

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
	"time"

	"encoding/json"
	"fmt"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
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
func (c luaCtx) Hosts() abi.Hosts {
	h := abi.Hosts{Widgets: c.r.opts.Widgets, Display: c.r.opts.Display}
	if v, ok := focusFns.Load(c.r); ok {
		h.Focus = v.(FocusFunc)
	}
	if _, ok := c.r.host.(ClipboardHost); ok {
		if v, ok := clipFns.Load(c.r); ok {
			h.ClipboardSet = func(world, text string) error { return v.(ClipboardFunc)(c.so.name, world, text) }
		}
		if v, ok := clipReadFns.Load(c.r); ok {
			h.ClipboardGet = func(world string) (string, error) { return v.(ClipboardReadFunc)(c.so.name, world) }
		}
	}
	if v, ok := arrangementHosts.Load(c.r); ok {
		h.ArrangementPath = v.(ArrangementHost).Path
	}
	if v, ok := hintFns.Load(c.r); ok {
		h.Hints = abi.HintsFunc(v.(HintsFunc))
	}
	if reg, kh := c.r.keysReg(); reg != nil {
		h.Keys, h.KeyCommand = reg, kh.KeyCommand
	}
	h.GMCP = c.r.gmcpState()
	h.State = c.r.opts.State
	if sh := c.r.SessionHostOf(); sh != nil {
		h.Session = sh
	}
	h.Input = c.r.InputLine()
	if sh := c.r.Settings(); sh != nil {
		h.Settings = sh
	}
	if v, ok := gplusFns.Load(c.r); ok {
		h.GPlus = v.(func(string) any)
	}
	if v, ok := controlFns.Load(c.r); ok {
		h.Control = v.(func(string) any)
	}
	return h
}
func (c luaCtx) GamePackage() bool {
	if ch, ok := c.r.host.(ClipboardHost); ok {
		switch ch.ClipboardPrincipal(c.r.cur.world, c.so.name).Kind {
		case perm.WorldPkg, perm.Game:
			return true
		}
	}
	return false
}
func (c luaCtx) Official() bool    { return false }
func (c luaCtx) UIOwner() ui.Owner { return c.r.uiOwner(c.so) }
func (c luaCtx) WMFor(world string) *wm.WM {
	if v, ok := arrangementHosts.Load(c.r); ok {
		if h := v.(ArrangementHost); h.WM != nil {
			if m := h.WM(world); m != nil {
				return m
			}
		}
	}
	return c.r.worldWM(world)
}
func (c luaCtx) ArrangementChanged(world string) {
	if v, ok := arrangementHosts.Load(c.r); ok {
		if h := v.(ArrangementHost); h.Changed != nil {
			h.Changed(world)
		}
	}
	c.r.FireEventFor(world, "arrangement.changed", map[string]any{"world": world}, true)
}
func (c luaCtx) Now() time.Time { return c.r.clock.Now() }
func (c luaCtx) Ask(capability string) error {
	p := gmcpkg.EnginePermission(capability)
	if c.r.wants(c.so, p) {
		return nil
	}
	return fmt.Errorf("%w: %v", abi.ErrPermission, c.r.refusal(c.so, p))
}
func (c luaCtx) Owner() string      { return c.so.name }
func (c luaCtx) KeyOwner() string   { return keyOwnerLua(c.r.cur.world, c.so.name) }
func (c luaCtx) HintsOwner() string { return "user" } // Lua scripts are the user's (a package of the standard shares the user's category)
func (c luaCtx) Session() string    { return c.r.protocolSession() }
func (c luaCtx) OwnerKey() string   { return "lua:" + c.so.name }
func (c luaCtx) ReplayMark() uint64 { return c.so.gmcpMark }
func (c luaCtx) Hold(cancel func()) int {
	h := c.r.gnHandle(c.so.name)
	c.r.gn.subs[h] = cancel
	return h
}
func (c luaCtx) Release(h int) {
	if c.r.gn.owners[h] == c.so.name {
		c.r.gnOff(h)
	}
}
func (c luaCtx) Active() bool     { return !c.r.closed && !c.so.gone }
func (c luaCtx) Language() string { return "lua" }
func (c luaCtx) Log(level, text string) {
	lv := LogInfo
	switch level {
	case "warn":
		lv = LogWarn
	case "error":
		lv = LogError
	}
	c.r.logf(lv, c.so.name, "%s", text)
}
func (c luaCtx) ExecAllowed(string) bool { return false } // Lua has no wpmu.exec

type luaFunc struct {
	r     *Runtime
	so    *scriptEnv
	fn    *glua.LFunction
	world string // the world the function was given in
}

func (f luaFunc) Call(args ...any) (any, error) {
	lv := make([]glua.LValue, len(args))
	for i, a := range args {
		lv[i] = toLua(f.r.L, a)
	}
	v, err := f.r.Call(CallHandler, f.so.name, f.world, f.fn, lv...)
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
		return luaFunc{r, so, x, r.cur.world}, nil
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
			if e.Raise {
				L.RaiseError("wpmu.%s: %s", e.Path, err.Error())
			}
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		c := luaCtx{r, so}
		if e.Effects && !c.Live() {
			L.Push(glua.LFalse)
			return 1
		}
		a := make(abi.Args, L.GetTop())
		for i := range a {
			if i < len(e.Params) && e.Params[i].Type == "json" {
				if v := L.Get(i + 1); v != glua.LNil {
					x, err := fromLua(v)
					if err != nil {
						L.ArgError(i+1, err.Error())
					}
					raw, err := json.Marshal(x)
					if err != nil {
						L.ArgError(i+1, err.Error())
					}
					a[i] = json.RawMessage(raw)
				}
				continue
			}
			p, err := r.plainValue(so, L.Get(i+1), 0)
			if err != nil {
				L.ArgError(i+1, err.Error())
			}
			a[i] = p
		}
		v, err := abi.Invoke(c, e, a)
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

// luaAdapters are the hand-written adapters of abi.Adapter entries, by path (none yet): each
// returns the Lua function to put at the path.
var luaAdapters = map[string]func(r *Runtime, so *scriptEnv, e *abi.Entry) glua.LGFunction{}

// luaBinder is the Lua binder of the table: the ONLY Lua-specific code for table entries.
type luaBinder struct {
	r  *Runtime
	L  *glua.LState
	so *scriptEnv
	sq *glua.LTable
}

func (luaBinder) Name() string { return "lua" }

func (b luaBinder) Bind(e *abi.Entry) error {
	if e.ClientOnly {
		return nil // Lua is one state per world: no client-level script
	}
	fn := b.r.bindEntry(b.L, b.so, e)
	if e.TierOf() == abi.Adapter {
		ad, ok := luaAdapters[e.Path]
		if !ok {
			return abi.ErrNoAdapter
		}
		fn = ad(b.r, b.so, e)
	}
	L := b.L
	path := e.Path
	if e.LuaPath != "" {
		path = e.LuaPath
	}
	parts := strings.Split(path, ".")
	t := b.sq
	for _, p := range parts[:len(parts)-1] {
		switch next := t.RawGetString(p).(type) {
		case *glua.LTable:
			t = next
		case *glua.LFunction:
			// a function that is also a namespace (wpmu.log(text) and wpmu.log.info(text)): a callable table
			nt, mt := L.CreateTable(0, 4), L.CreateTable(0, 1)
			orig := next
			mt.RawSetString("__call", L.NewFunction(func(L *glua.LState) int {
				n := L.GetTop()
				L.Push(orig)
				for i := 2; i <= n; i++ {
					L.Push(L.Get(i))
				}
				L.Call(n-1, glua.MultRet)
				return L.GetTop() - n
			}))
			L.SetMetatable(nt, mt)
			t.RawSetString(p, nt)
			t = nt
		default:
			nt := L.CreateTable(0, 4)
			t.RawSetString(p, nt)
			t = nt
		}
	}
	t.RawSetString(parts[len(parts)-1], L.NewFunction(fn))
	return nil
}

// bindABI puts every entry of the table at its path under the wpmu table sq.
func (r *Runtime) bindABI(L *glua.LState, so *scriptEnv, sq *glua.LTable) {
	if g := r.gmcpState(); g != nil {
		if p := r.std[so.name]; p != nil {
			world := p.World
			if r.opts.Session != nil {
				world = r.opts.Session(world)
			}
			so.gmcpMark = g.Seq(world)
		}
	}
	abi.BindAll(luaBinder{r: r, L: L, so: so, sq: sq})
}

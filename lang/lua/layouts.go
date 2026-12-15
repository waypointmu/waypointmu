// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// layouts.go: wpmu.ui.layouts and wpmu.world.gplus() for Lua, the same names and shapes as the
// JavaScript ones (lang/js api_layout.go, api_worldgplus.go), for the script's own world:
//
//	wpmu.ui.layouts.save(name) / load(name) / remove(name)   -> true, or nil and a message
//	wpmu.ui.layouts.list()                                   -> names
//	wpmu.ui.layouts.export(name)                             -> the document as a table
//	wpmu.ui.layouts.import(doc)                              -> names (doc: a table or JSON text)
//	wpmu.world.gplus()                                       -> {active, layout, views}
//
// A package of the standard needs the ui:layout permission for wpmu.ui.layouts; the player's own
// scripts have it. A Lua script is always one world's, so there is no {world} option.

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// LayoutsHost is what wpmu.ui.layouts needs from a client.
type LayoutsHost struct {
	Path  func(world string) string // the world's panel-layouts file
	WM    func(world string) *wm.WM // its window manager
	Front string                    // "gui" or "tui"
}

var layoutHosts, gplusFns sync.Map // *Runtime -> LayoutsHost / func(world string) any

// SetLayouts gives the runtime's scripts wpmu.ui.layouts.
func (r *Runtime) SetLayouts(h LayoutsHost) { layoutHosts.Store(r, h) }

// SetGPlus gives the runtime's scripts wpmu.world.gplus().
func (r *Runtime) SetGPlus(fn func(world string) any) { gplusFns.Store(r, fn) }

func (r *Runtime) layoutsTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 6)
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	perm := gmcpkg.EnginePermission("ui:layout")
	with := func(fn func(L *glua.LState, h LayoutsHost, path, world string) int) *glua.LFunction {
		return L.NewFunction(func(L *glua.LState) int {
			if !r.may(so, perm) {
				return fail(L, r.refusal(so, perm))
			}
			v, ok := layoutHosts.Load(r)
			if !ok || r.cur.world == "" {
				L.Push(glua.LNil)
				L.Push(glua.LString("layouts are not available in this client"))
				return 2
			}
			h := v.(LayoutsHost)
			return fn(L, h, h.Path(r.cur.world), r.cur.world)
		})
	}
	window := func(h LayoutsHost, world string) (*wm.WM, string) {
		if h.WM == nil {
			return nil, ""
		}
		m := h.WM(world)
		if m == nil {
			return nil, ""
		}
		if hs := m.Heads(); len(hs) > 0 {
			return m, hs[0].ID
		}
		return m, ""
	}
	t.RawSetString("save", with(func(L *glua.LState, h LayoutsHost, path, world string) int {
		name := L.CheckString(1)
		m, head := window(h, world)
		if err := wm.SaveNamedLayout(m, path, world, name, head, h.Front, time.Now()); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	}))
	t.RawSetString("load", with(func(L *glua.LState, h LayoutsHost, path, world string) int {
		name := L.CheckString(1)
		if err := wm.CheckLayoutName(name); err != nil {
			return fail(L, err)
		}
		m, head := window(h, world)
		if err := wm.LoadNamedLayout(m, path, world, name, head, h.Front, time.Now()); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	}))
	t.RawSetString("list", with(func(L *glua.LState, _ LayoutsHost, path, _ string) int {
		out := L.NewTable()
		for _, n := range wm.LayoutNames(path) {
			out.Append(glua.LString(n))
		}
		L.Push(out)
		return 1
	}))
	t.RawSetString("remove", with(func(L *glua.LState, _ LayoutsHost, path, world string) int {
		name := L.CheckString(1)
		if err := wm.CheckLayoutName(name); err != nil {
			return fail(L, err)
		}
		if err := wm.DeleteProfile(path, world, name); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	}))
	t.RawSetString("export", with(func(L *glua.LState, _ LayoutsHost, path, _ string) int {
		name := L.CheckString(1)
		if err := wm.CheckLayoutName(name); err != nil {
			return fail(L, err)
		}
		b, err := wm.ExportLayouts(path, name)
		if err != nil {
			return fail(L, err)
		}
		var doc any
		if err := json.Unmarshal(b, &doc); err != nil {
			return fail(L, err)
		}
		L.Push(toLua(L, doc))
		return 1
	}))
	t.RawSetString("import", with(func(L *glua.LState, _ LayoutsHost, path, world string) int {
		var raw []byte
		if s, ok := L.Get(1).(glua.LString); ok {
			raw = []byte(s)
		} else {
			v, err := fromLua(L.CheckTable(1))
			if err == nil {
				raw, err = json.Marshal(v)
			}
			if err != nil {
				return fail(L, err)
			}
		}
		names, err := wm.ImportLayoutData(path, world, raw)
		if err != nil {
			return fail(L, err)
		}
		out := L.NewTable()
		for _, n := range names {
			out.Append(glua.LString(n))
		}
		L.Push(out)
		return 1
	}))
	return t
}

// worldTable is wpmu.world: still the function that names the current world (it is called through
// __call), with gplus beside it.
func (r *Runtime) worldTable(L *glua.LState, name glua.LValue) *glua.LTable {
	t := L.CreateTable(0, 1)
	mt := L.CreateTable(0, 1)
	mt.RawSetString("__call", L.NewFunction(func(L *glua.LState) int {
		L.Push(name)
		L.Call(0, 1)
		return 1
	}))
	L.SetMetatable(t, mt)
	t.RawSetString("gplus", L.NewFunction(func(L *glua.LState) int {
		v, ok := gplusFns.Load(r)
		if !ok || r.cur.world == "" {
			L.Push(glua.LNil)
			L.Push(glua.LString("GMCP+ state is not available in this client"))
			return 2
		}
		b, err := json.Marshal(v.(func(string) any)(r.cur.world))
		var out any
		if err == nil {
			err = json.Unmarshal(b, &out)
		}
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(toLua(L, out))
		return 1
	}))
	return t
}

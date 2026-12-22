// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// arrangement.go: wpmu.ui.arrangement and wpmu.world.gplus() for Lua, the same names and shapes
// as the JavaScript ones (lang/js api_arrangement.go, api_worldgplus.go), for the script's own world:
//
//	wpmu.ui.arrangement.get()    -> the arrangement as a table, or nil and a message
//	wpmu.ui.arrangement.set(a)   -> true, or nil and a message
//	wpmu.world.gplus()           -> {active, layout, views}
//	wpmu.world.control()         -> {controller, mine}
//
// A package of the standard needs the ui:arrangement permission for wpmu.ui.arrangement; the
// player's own scripts have it. A Lua script is always one world's, so there is no {world} option.
// A change raises the event arrangement.changed {world} in the script's runtime.

import (
	"encoding/json"
	"sync"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// ArrangementHost is what wpmu.ui.arrangement needs from a client.
type ArrangementHost struct {
	Path    func(world string) string // the world's arrangement file
	WM      func(world string) *wm.WM // its window manager
	Front   string                    // "gui" or "tui"
	Changed func(world string)        // told after a set; nil: the runtime's own event only
}

var arrangementHosts, gplusFns, controlFns sync.Map // *Runtime -> ArrangementHost / func(world string) any

// SetArrangement gives the runtime's scripts wpmu.ui.arrangement.
func (r *Runtime) SetArrangement(h ArrangementHost) { arrangementHosts.Store(r, h) }

// SetGPlus gives the runtime's scripts wpmu.world.gplus().
func (r *Runtime) SetGPlus(fn func(world string) any) { gplusFns.Store(r, fn) }

// SetControl gives the runtime's scripts wpmu.world.control(): who controls the world's session,
// {controller = label, mine = boolean} (head/control.Info; the same as JS wpmu.world.control).
func (r *Runtime) SetControl(fn func(world string) any) { controlFns.Store(r, fn) }

func (r *Runtime) arrangementTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 2)
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	perm := gmcpkg.EnginePermission("ui:arrangement")
	with := func(fn func(L *glua.LState, h ArrangementHost, m *wm.WM, head, world string) int) *glua.LFunction {
		return L.NewFunction(func(L *glua.LState) int {
			if !r.may(so, perm) {
				return fail(L, r.refusal(so, perm))
			}
			v, ok := arrangementHosts.Load(r)
			if !ok || r.cur.world == "" {
				L.Push(glua.LNil)
				L.Push(glua.LString("arrangements are not available in this client"))
				return 2
			}
			h := v.(ArrangementHost)
			var m *wm.WM
			head := ""
			if h.WM != nil {
				if m = h.WM(r.cur.world); m != nil {
					if hs := m.Heads(); len(hs) > 0 {
						head = hs[0].ID
					}
				}
			}
			return fn(L, h, m, head, r.cur.world)
		})
	}
	t.RawSetString("get", with(func(L *glua.LState, h ArrangementHost, m *wm.WM, head, world string) int {
		b, err := wm.ReadArrangement(m, h.Path(world), head, h.Front)
		var doc any
		if err == nil {
			err = json.Unmarshal(b, &doc)
		}
		if err != nil {
			return fail(L, err)
		}
		L.Push(toLua(L, doc))
		return 1
	}))
	t.RawSetString("capabilities", with(func(L *glua.LState, h ArrangementHost, m *wm.WM, head, world string) int {
		doc := map[string]any{"inputBarModes": wm.CapsOf(h.Front).InputBarModes}
		L.Push(toLua(L, doc))
		return 1
	}))
	t.RawSetString("set", with(func(L *glua.LState, h ArrangementHost, m *wm.WM, head, world string) int {
		tb := L.CheckTable(1)
		raw := []byte("{}")
		if k, _ := tb.Next(glua.LNil); k != glua.LNil {
			v, err := fromLua(tb)
			if err == nil {
				raw, err = json.Marshal(v)
			}
			if err != nil {
				return fail(L, err)
			}
		}
		if err := wm.SetArrangement(m, h.Path(world), world, head, h.Front, raw, r.clock.Now()); err != nil {
			return fail(L, err)
		}
		if h.Changed != nil {
			h.Changed(world)
		}
		r.FireEventFor(world, "arrangement.changed", map[string]any{"world": world}, true)
		L.Push(glua.LTrue)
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
	t.RawSetString("control", L.NewFunction(func(L *glua.LState) int {
		v, ok := controlFns.Load(r)
		if !ok || r.cur.world == "" {
			L.Push(glua.LNil)
			L.Push(glua.LString("control state is not available in this client"))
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

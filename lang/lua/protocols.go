// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// wpmu.gmcp.supports and wpmu.msdp, as in JavaScript.

import (
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/gmcp"
)

func (r *Runtime) gmcpState() *gmcp.State { return r.opts.GMCP }

func (r *Runtime) protocolSession() string {
	if r.opts.Session != nil {
		return r.opts.Session(r.cur.world)
	}
	return r.cur.world
}

func (r *Runtime) protocolTables(L *glua.LState, so *scriptEnv, api *glua.LTable) {
	fail := func(L *glua.LState, why string) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(why))
		return 2
	}
	// owner holds the entries, so that two packages asking for one do not withdraw each other's
	owner := "lua:" + so.name
	change := func(add bool) *glua.LFunction {
		return L.NewFunction(func(L *glua.LState) int {
			entry := L.CheckString(1)
			g := r.gmcpState()
			if g == nil {
				return fail(L, "GMCP is not available")
			}
			var err error
			if add {
				if p := "waypointmu-engine/gmcp:supports"; !r.may(so, p) {
					return fail(L, r.refusal(so, p).Error())
				}
				err = g.AddSupportsAs(r.protocolSession(), owner, entry)
			} else {
				err = g.RemoveSupportsAs(r.protocolSession(), owner, entry)
			}
			if err != nil {
				return fail(L, err.Error())
			}
			L.Push(glua.LTrue)
			return 1
		})
	}
	msdp := L.CreateTable(0, 3)
	msdp.RawSetString("get", L.NewFunction(func(L *glua.LState) int {
		g := r.gmcpState()
		if g == nil {
			L.Push(glua.LNil)
			return 1
		}
		var v any = g.MSDP(r.protocolSession())
		if name := L.OptString(1, ""); name != "" {
			v = v.(map[string]any)[name]
		}
		L.Push(toLua(L, v))
		return 1
	}))
	msdp.RawSetString("on", L.NewFunction(func(L *glua.LState) int {
		f := L.CheckFunction(1)
		g := r.gmcpState()
		if g == nil {
			return fail(L, "MSDP is not available")
		}
		world := r.cur.world
		h := r.gnHandle(so.name)
		r.gn.subs[h] = g.OnMSDP(r.protocolSession(), func(name string, value any) {
			r.gnFire(h, so.name, world, f, glua.LString(name), toLua(r.L, value))
		})
		L.Push(glua.LNumber(h))
		return 1
	}))
	msdp.RawSetString("off", L.NewFunction(func(L *glua.LState) int {
		if h := L.CheckInt(1); r.gn.owners[h] == so.name {
			r.gnOff(h)
		}
		return 0
	}))
	api.RawSetString("msdp", msdp)
	gt, ok := api.RawGetString("gmcp").(*glua.LTable)
	if !ok {
		gt = L.NewTable()
		api.RawSetString("gmcp", gt)
	}
	supports := L.CreateTable(0, 2)
	supports.RawSetString("add", change(true))
	supports.RawSetString("remove", change(false))
	gt.RawSetString("supports", supports)
}

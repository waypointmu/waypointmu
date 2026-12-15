// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// wpmu.gmcp.supports: what a script asks a game to send, as in JavaScript.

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

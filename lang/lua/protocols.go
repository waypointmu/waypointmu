// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// wpmu.gmcp.supports and wpmu.msdp, as in JavaScript.

import (
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/perm"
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
	msdp := L.CreateTable(0, 4)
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
	// wpmu.msdp.send(name, value): one MSDP variable to the game, with the permission gmcp:MSDP
	// (as JavaScript). It fails with "MSDP is not available" when the game has not negotiated MSDP.
	msdp.RawSetString("send", L.NewFunction(func(L *glua.LState) int {
		if p := "waypointmu-engine/" + string(perm.GMCP("MSDP")); !r.may(so, p) {
			return fail(L, r.refusal(so, p).Error())
		}
		g := r.gmcpState()
		if g == nil {
			return fail(L, "MSDP is not available")
		}
		value, err := fromLua(L.Get(2))
		if err != nil {
			return fail(L, err.Error())
		}
		if err := g.SendMSDP(r.protocolSession(), L.CheckString(1), value); err != nil {
			return fail(L, err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	}))
	msdp.RawSetString("off", L.NewFunction(func(L *glua.LState) int {
		if h := L.CheckInt(1); r.gn.owners[h] == so.name {
			r.gnOff(h)
		}
		return 0
	}))
	api.RawSetString("msdp", msdp)
	api.RawSetString("fs", r.fsWatchTable(L, so)) // fswatch.go
	// wpmu.dialog.prompt({title=, label=, value=}, fn): fn(text), or fn(nil) when the player cancels
	dialog, ok := api.RawGetString("dialog").(*glua.LTable)
	if !ok {
		dialog = L.NewTable()
		api.RawSetString("dialog", dialog)
	}
	dialog.RawSetString("prompt", L.NewFunction(func(L *glua.LState) int {
		t, f := L.CheckTable(1), L.CheckFunction(2)
		if r.opts.Prompt == nil {
			return fail(L, "this client has no dialogs")
		}
		str := func(k string) string {
			if s, ok := t.RawGetString(k).(glua.LString); ok {
				return string(s)
			}
			return ""
		}
		world := r.cur.world
		h := r.gnHandle(so.name)
		r.gn.subs[h] = func() {}
		p := core.PromptSpec{Title: str("title"), Label: str("label"), Value: str("value")}
		err := r.opts.Prompt(world, strings.TrimPrefix(so.name, "pkg:"), p.Clean(), func(text string, ok bool) {
			if r.gn.owners[h] != so.name {
				return // unloaded meanwhile
			}
			v := glua.LValue(glua.LNil)
			if ok {
				v = glua.LString(text)
			}
			r.gnFire(h, so.name, world, f, v)
			r.gnOff(h)
		})
		if err != nil {
			r.gnOff(h)
			return fail(L, err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	}))
	gt, ok := api.RawGetString("gmcp").(*glua.LTable)
	if !ok {
		gt = L.NewTable()
		api.RawSetString("gmcp", gt)
	}
	supports := L.CreateTable(0, 2)
	supports.RawSetString("add", change(true))
	supports.RawSetString("remove", change(false))
	gt.RawSetString("supports", supports)
	var mark uint64
	if g := r.gmcpState(); g != nil {
		if p := r.std[so.name]; p != nil {
			world := p.World
			if r.opts.Session != nil {
				world = r.opts.Session(world)
			}
			mark = g.Seq(world)
		}
	}
	gt.RawSetString("replayed", L.NewFunction(func(L *glua.LState) int {
		g := r.gmcpState()
		L.Push(glua.LBool(g != nil && g.Replayed(r.protocolSession(), L.CheckString(1), mark)))
		return 1
	}))
}

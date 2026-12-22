// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// wpmu.gmcp.supports and wpmu.msdp, as in JavaScript.

import (
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/core"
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
	// wpmu.fs: the watch functions (fswatch.go) join the file entries the table bound
	fsT, ok := api.RawGetString("fs").(*glua.LTable)
	if !ok {
		fsT = L.NewTable()
		api.RawSetString("fs", fsT)
	}
	r.fsWatchTable(L, so).ForEach(func(k, v glua.LValue) { fsT.RawSet(k, v) })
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
}

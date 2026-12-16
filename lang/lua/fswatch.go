// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"fmt"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/fswatch"
)

// MaxFileWatches is how many files a package may watch at once (wpmu.fs.watch), as in JavaScript.
const maxFileWatches = 32

// fsWatchTable is wpmu.fs: watch(path, fn) and unwatch(handle). The file must be in the package's
// own folder (fswatch.DirStat); fn(path) runs when it changes, looked at once a second.
func (r *Runtime) fsWatchTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 2)
	t.RawSetString("watch", L.NewFunction(func(L *glua.LState) int {
		name, f := L.CheckString(1), L.CheckFunction(2)
		p := r.std[so.name]
		if p == nil || p.Dir == "" {
			return fail(L, "files are not available")
		}
		if len(r.watches) >= maxFileWatches {
			return fail(L, fmt.Sprintf("a package may watch %d files", maxFileWatches))
		}
		w, err := fswatch.New(fswatch.DirStat(p.Dir), name)
		if err != nil {
			return fail(L, err.Error())
		}
		world := r.cur.world
		h := r.gnHandle(so.name)
		gen := r.gen
		var tick func()
		tick = func() {
			if r.closed || r.gen != gen {
				return
			}
			if _, live := r.gn.subs[h]; !live {
				return // unwatched
			}
			if w.Changed() {
				r.gnFire(h, so.name, world, f, glua.LString(name))
			}
			if _, live := r.gn.subs[h]; live {
				r.gn.subs[h] = r.host.Schedule(fswatch.Interval, tick)
			}
		}
		r.gn.subs[h] = r.host.Schedule(fswatch.Interval, tick)
		if r.watches == nil {
			r.watches = map[int]bool{}
		}
		r.watches[h] = true
		L.Push(glua.LNumber(h))
		return 1
	}))
	t.RawSetString("unwatch", L.NewFunction(func(L *glua.LState) int {
		if h := L.CheckInt(1); r.watches[h] && r.gn.owners[h] == so.name {
			delete(r.watches, h)
			r.gnOff(h)
		}
		return 0
	}))
	return t
}

// fail returns nil and the message, the way the other Lua calls report an error.
func fail(L *glua.LState, why string) int {
	L.Push(glua.LNil)
	L.Push(glua.LString(why))
	return 2
}

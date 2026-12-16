// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"sync"

	glua "github.com/waypointmu/gopher-lua"
)

// UseFunc switches a widget or an available package on for a world. player says the calling code
// is the player's own script, not a package's.
type UseFunc func(world, owner string, player bool, id string) error

var useFns sync.Map // *Runtime -> UseFunc

// SetUse gives the runtime's scripts wpmu.use(id). nil removes it.
func (r *Runtime) SetUse(fn UseFunc) {
	if fn == nil {
		useFns.Delete(r)
		return
	}
	useFns.Store(r, fn)
}

func (r *Runtime) luaUse(L *glua.LState, so *scriptEnv) int {
	id := L.CheckString(1)
	if !r.cur.live {
		L.Push(glua.LFalse)
		return 1
	}
	v, ok := useFns.Load(r)
	if !ok {
		L.Push(glua.LNil)
		L.Push(glua.LString("this client has no widgets to switch on"))
		return 2
	}
	player := !r.isConfined() && r.std[so.name] == nil &&
		!strings.HasPrefix(so.name, "pkg:") && !strings.HasPrefix(so.name, "ext:")
	if err := v.(UseFunc)(r.cur.world, so.name, player, id); err != nil {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	L.Push(glua.LTrue)
	return 1
}

// UnloadFile removes a script loaded with LoadFile: what it made goes, and Reload no longer
// re-runs it.
func (r *Runtime) UnloadFile(name string) {
	if r.closed {
		return
	}
	kept := r.units[:0]
	for _, u := range r.units {
		if u.kind != "file" || u.name != name {
			kept = append(kept, u)
		}
	}
	r.units = kept
	r.Unload(name)
}

// HasFile reports whether name is a script loaded with LoadFile.
func (r *Runtime) HasFile(name string) bool {
	if r.closed {
		return false
	}
	for _, u := range r.units {
		if u.kind == "file" && u.name == name {
			return true
		}
	}
	return false
}

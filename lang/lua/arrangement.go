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
	"sync"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// ArrangementHost is what wpmu.ui.arrangement needs from a client.
type ArrangementHost struct {
	Path func(world string) string // the world's arrangement file
	// Default takes a package's starting widget layout (set with {default: true}).
	Default func(world, owner string, arrangement []byte) (bool, error)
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
	// gplus and control are entries of the language-neutral table (abi/world.go), bound by abi_bind.go
	return t
}

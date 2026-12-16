// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// luaWindowSize is wpmu.ui.windowSize(name) (main false) and wpmu.ui.mainSize() (main true): {w=, h=}
// in cells for a window the script may see, on the size head (wm.SizeHead), or nil when there is no
// such window, no window manager, or no head.
func (r *Runtime) luaWindowSize(L *glua.LState, so *scriptEnv, name string, main bool) int {
	m := r.worldWM(r.uiWorld(so))
	if m == nil {
		L.Push(glua.LNil)
		return 1
	}
	owner := r.uiOwner(so)
	var s wm.CellSize
	var ok bool
	if main {
		s, ok = m.MainSize(owner)
	} else {
		s, ok = m.WindowSize(owner, name)
	}
	if !ok {
		L.Push(glua.LNil)
		return 1
	}
	t := L.NewTable()
	t.RawSetString("w", glua.LNumber(s.W))
	t.RawSetString("h", glua.LNumber(s.H))
	L.Push(t)
	return 1
}

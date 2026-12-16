// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// luaPointer is wpmu.ui.pointer(): {x=, y=, inside=} in cells for the last pointer position a head
// reported (wm.SetPointer), or nil before any head has. Any window of the script's may read it.
func luaPointer(L *glua.LState) int {
	p := wm.Pointer()
	if p == nil {
		L.Push(glua.LNil)
		return 1
	}
	t := L.NewTable()
	t.RawSetString("x", glua.LNumber(p.X))
	t.RawSetString("y", glua.LNumber(p.Y))
	t.RawSetString("inside", glua.LBool(p.Inside))
	L.Push(t)
	return 1
}

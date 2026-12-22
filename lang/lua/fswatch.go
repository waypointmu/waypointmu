// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import glua "github.com/waypointmu/gopher-lua"

// fail returns nil and the message, the way the other Lua calls report an error.
func fail(L *glua.LState, why string) int {
	L.Push(glua.LNil)
	L.Push(glua.LString(why))
	return 2
}

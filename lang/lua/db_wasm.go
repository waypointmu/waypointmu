// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js && wasm

package lua

import glua "github.com/itsnotyoutoday/gopher-lua"

// In a browser build there is no store (modernc.org/sqlite has no js/wasm port; 15-web.md):
// wpmu.db.open answers nil and why, as it does where the host offers no databases.

type openDBs struct{}

func (openDBs) closeAll() {}

func (r *Runtime) dbTable(L *glua.LState, _ *scriptEnv) *glua.LTable {
	t := L.NewTable()
	t.RawSetString("open", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LNil)
		L.Push(glua.LString("databases are not available in this client"))
		return 2
	}))
	return t
}

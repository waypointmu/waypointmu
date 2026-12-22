// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// stdnames.go: the small JS functions Lua lacked, with the same names, arguments and results
// (lang/js api_stdnames.go, api_claim.go, api.go):
//
// (crypto, encoding and navigator are entries of the language-neutral table, abi/stdnames.go,
// bound by abi_bind.go.)
//
//	wpmu.perm.has(cap)                 -> whether this script holds the permission cap
//	wpmu.log.info/warn/error(text)     (wpmu.log(text [, level]) still works: log is a callable table)
//
// Errors are nil and a message. wpmu.perm.request is not offered: it waits for the player's
// answer, and Lua has no promise (the first use of a guarded call asks, as before).

import (
	"strings"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
)

const (
	maxRandomBytes = 64 * 1024
	maxDigestBytes = 16 * 1024 * 1024
)

func (r *Runtime) stdNames(L *glua.LState, so *scriptEnv, sq *glua.LTable) {
	pt := L.CreateTable(0, 1)
	pt.RawSetString("has", L.NewFunction(func(L *glua.LState) int {
		cap := L.CheckString(1)
		if strings.HasPrefix(cap, "exec:") {
			L.Push(glua.LFalse) // Lua has no wpmu.exec
			return 1
		}
		L.Push(glua.LBool(r.may(so, gmcpkg.EnginePermission(cap))))
		return 1
	}))
	sq.RawSetString("perm", pt)

	// wpmu.log stays callable; the JS names are its fields
	logFn, _ := sq.RawGetString("log").(*glua.LFunction)
	if logFn != nil {
		lt := L.CreateTable(0, 3)
		for _, lvl := range []string{"info", "warn", "error"} {
			lvl := lvl
			lt.RawSetString(lvl, L.NewFunction(func(L *glua.LState) int {
				L.Push(logFn)
				L.Push(L.Get(1))
				L.Push(glua.LString(lvl))
				L.Call(2, 0)
				return 0
			}))
		}
		mt := L.CreateTable(0, 1)
		mt.RawSetString("__call", L.NewFunction(func(L *glua.LState) int {
			n := L.GetTop()
			L.Push(logFn)
			for i := 2; i <= n; i++ {
				L.Push(L.Get(i))
			}
			L.Call(n-1, 0)
			return 0
		}))
		L.SetMetatable(lt, mt)
		sq.RawSetString("log", lt)
	}
}

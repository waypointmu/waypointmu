// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import glua "github.com/itsnotyoutoday/gopher-lua"

// Lua's debug reflection functions behind the Scripting setting lua_debug_reflection ("Allow Lua
// debug and reflection functions"; core.ScriptLimits.LuaDebugReflection: off by default, global
// with a per-world override). Every Mudlet package of a world shares one Lua state, so these let
// one package read and change another's captured variables, environments and metatables
// (docs/design/06-preferences-security.md, "Lua debug and reflection functions").
//
// Always there (Mudlet's library needs them): debug.getinfo, debug.traceback, debug.getlocal,
// debug.getmetatable. Gated (raise an error naming the setting while it is off):
//
//   - gopher-lua's debug.getupvalue, setupvalue, setlocal, getfenv, setfenv, setmetatable;
//   - Lua 5.1's debug.getregistry, sethook, gethook, upvalueid, upvaluejoin: gopher-lua has none of
//     them, so with the setting on they raise that WaypointMU's Lua does not have them.

// reflectionFns are the gated functions gopher-lua provides.
var reflectionFns = []string{"getupvalue", "setupvalue", "setlocal", "getfenv", "setfenv", "setmetatable"}

// reflectionMissing are Lua's reflection functions gopher-lua lacks.
var reflectionMissing = []string{"getregistry", "sethook", "gethook", "upvalueid", "upvaluejoin"}

// debugReflectionOff is the error a gated call raises while the setting is off.
const debugReflectionOff = "debug.%s is off: it can read and change other scripts' variables in this world's shared Lua state. " +
	"Allow it with the Scripting setting \"Allow Lua debug and reflection functions\" (lua_debug_reflection: /set lua_debug_reflection=on, " +
	"or /worldset <world> lua_debug_reflection=on for one world)"

// rawGetmetatable is Lua 5.1's debug.getmetatable: the metatable itself, never its __metatable
// field (gopher-lua's debug.getmetatable answers that field, which TableUtils then indexes).
func rawGetmetatable(L *glua.LState) int {
	switch v := L.CheckAny(1).(type) {
	case *glua.LTable:
		if v.Metatable != nil {
			L.Push(v.Metatable)
		} else {
			L.Push(glua.LNil)
		}
	case *glua.LUserData:
		if v.Metatable != nil {
			L.Push(v.Metatable)
		} else {
			L.Push(glua.LNil)
		}
	default:
		L.Push(L.GetMetatable(v)) // the type's shared metatable (strings)
	}
	return 1
}

func (m *Layer) debugReflection(d, full *glua.LTable) {
	d.RawSetString("getmetatable", m.L.NewFunction(rawGetmetatable))
	for _, k := range reflectionFns {
		k := k
		fn, ok := full.RawGetString(k).(*glua.LFunction)
		if !ok {
			continue
		}
		d.RawSetString(k, m.L.NewFunction(func(L *glua.LState) int {
			if !m.limits().DebugReflection {
				L.RaiseError(debugReflectionOff, k)
			}
			top := L.GetTop()
			L.Push(fn)
			for i := 1; i <= top; i++ {
				v := L.Get(i)
				if n, isNum := v.(glua.LNumber); isNum && i == 1 && k == "setlocal" {
					v = n + 1 // levels count from this wrapper's caller, as they would from setlocal's
				}
				L.Push(v)
			}
			L.Call(top, glua.MultRet)
			return L.GetTop() - top
		}))
	}
	for _, k := range reflectionMissing {
		k := k
		d.RawSetString(k, m.L.NewFunction(func(L *glua.LState) int {
			if !m.limits().DebugReflection {
				L.RaiseError(debugReflectionOff, k)
			}
			L.RaiseError("debug.%s is not available in WaypointMU's Lua (gopher-lua has no %s)", k, k)
			return 0
		}))
	}
}

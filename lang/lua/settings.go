// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sort"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/world"
)

// SettingsHost is the optional part of the Host behind wpmu.settings: the world's settings
// (world.ScriptSettings: its /worldset values, then the client's preferences in
// world.ScriptPrefs, which are TF variables). Scripts read every one and change only those
// world.ScriptCanWrite allows (their own "scriptvar_" names and world.ScriptPrefs); the runtime
// checks that before calling SetSetting or UnsetSetting, and the host checks again. A host
// without it gives scripts a wpmu.settings that answers nil and "settings are not available in
// this client".
type SettingsHost interface {
	world.ScriptSettings
}

// Settings is the host's settings, nil when it has none (the Mudlet layer's getConfig and
// setConfig use it).
func (r *Runtime) Settings() SettingsHost {
	if sh, ok := r.host.(SettingsHost); ok {
		return sh
	}
	return nil
}

const noSettings = "settings are not available in this client"

// settingsTable is wpmu.settings:
//
//	get(name)         the value (a string), or nil
//	set(name, value)  true, or nil and why not (only scriptvar_ names and world.ScriptPrefs)
//	unset(name)       true, or nil and why not (scriptvar_ names)
//	list()            {name = value, ...} of the world's settings
func (r *Runtime) settingsTable(L *glua.LState) *glua.LTable {
	t := L.CreateTable(0, 4)
	with := func(name string, f func(L *glua.LState, sh SettingsHost, world string) int) {
		t.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			sh := r.Settings()
			if sh == nil {
				L.Push(glua.LNil)
				L.Push(glua.LString(noSettings))
				return 2
			}
			if r.cur.world == "" {
				L.RaiseError("no current world")
			}
			return f(L, sh, r.cur.world)
		}))
	}
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	with("get", func(L *glua.LState, sh SettingsHost, w string) int {
		if v, ok := sh.Setting(w, L.CheckString(1)); ok {
			L.Push(glua.LString(v))
		} else {
			L.Push(glua.LNil)
		}
		return 1
	})
	with("set", func(L *glua.LState, sh SettingsHost, w string) int {
		name := L.CheckString(1)
		var value string
		switch v := L.CheckAny(2).(type) {
		case glua.LBool:
			value = map[bool]string{true: "on", false: "off"}[bool(v)]
		case glua.LNumber, glua.LString:
			value = v.String()
		default:
			L.ArgError(2, "string, number or boolean expected")
		}
		if err := world.CheckScriptWrite(name, value); err != nil {
			return fail(L, err)
		}
		if err := sh.SetSetting(w, name, value); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	})
	with("unset", func(L *glua.LState, sh SettingsHost, w string) int {
		name := L.CheckString(1)
		if err := world.CheckScriptWrite(name, ""); err != nil {
			return fail(L, err)
		}
		if err := sh.UnsetSetting(w, name); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	})
	with("list", func(L *glua.LState, sh SettingsHost, w string) int {
		names := sh.SettingNames(w)
		sort.Strings(names)
		out := L.CreateTable(0, len(names))
		for _, n := range names {
			if v, ok := sh.Setting(w, n); ok {
				out.RawSetString(n, glua.LString(v))
			}
		}
		L.Push(out)
		return 1
	})
	return t
}

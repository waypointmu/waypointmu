// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/keys"
)

// KeysHost is the optional part of the Host behind wpmu.keys: the client's global key bindings
// (keys.Registry) and the runner for a binding made with a command string. A host without them
// refuses keys.bind ("not available in this client").
type KeysHost interface {
	Keys() *keys.Registry
	// KeyCommand sends text as a typed command in world, for owner's key binding. The head
	// implements it.
	KeyCommand(world, owner, text string) error
}

var errNoKeysLua = errors.New("key bindings are not available in this client")

// keysReg is the host's registry, nil when the host has none.
func (r *Runtime) keysReg() (*keys.Registry, KeysHost) {
	if kh, ok := r.host.(KeysHost); ok {
		return kh.Keys(), kh
	}
	return nil, nil
}

// keyOwnerLua names a script's bindings in the registry: the world and the script.
func keyOwnerLua(world, name string) string {
	return "lua\x00" + world + "\x00" + name
}

// keysTable is wpmu.keys (Mudlet's enableKey, disableKey, tempKey and killKey), the same as the
// JavaScript binding (lang/js/api_keys.go). It needs the input permission.
//
//	bind(chord, handler)  handler is a function, run when the chord is pressed, or a command string
//	                      sent as the player's typed command; returns the id
//	unbind(id)            removes the binding
//	enable(id, on)        turns it on or off
//
// Errors raise. A binding goes when its script is unloaded or the runtime closes.
func (r *Runtime) keysTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 3)
	gate := func(L *glua.LState) *keys.Registry {
		if !r.wants(so, "input") {
			L.RaiseError("wpmu.keys: %s", r.refusal(so, "input").Error())
		}
		reg, _ := r.keysReg()
		if reg == nil {
			L.RaiseError("wpmu.keys: %s", errNoKeysLua.Error())
		}
		return reg
	}
	t.RawSetString("bind", L.NewFunction(func(L *glua.LState) int {
		reg := gate(L)
		chord := L.CheckString(1)
		world, owner := r.cur.world, keyOwnerLua(r.cur.world, so.name)
		var act func()
		switch h := L.Get(2).(type) {
		case *glua.LFunction:
			act = func() { _, _ = r.Call(CallHandler, so.name, world, h) }
		case glua.LString:
			text := string(h)
			if text == "" {
				L.ArgError(2, "a function or a command expected")
			}
			_, kh := r.keysReg()
			if kh == nil {
				L.RaiseError("wpmu.keys.bind: typed commands for key bindings are not available in this client")
			}
			act = func() {
				if err := kh.KeyCommand(world, so.name, text); err != nil {
					r.host.Notify("keys", err.Error())
				}
			}
		default:
			L.ArgError(2, "a function or a command expected")
		}
		id, err := reg.Bind(owner, chord, act)
		if err != nil {
			L.RaiseError("wpmu.keys.bind: %s", err.Error())
		}
		L.Push(glua.LNumber(id))
		return 1
	}))
	t.RawSetString("unbind", L.NewFunction(func(L *glua.LState) int {
		reg := gate(L)
		if err := reg.Unbind(keyOwnerLua(r.cur.world, so.name), L.CheckInt(1)); err != nil {
			L.RaiseError("wpmu.keys.unbind: %s", err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	}))
	t.RawSetString("enable", L.NewFunction(func(L *glua.LState) int {
		reg := gate(L)
		if err := reg.Enable(keyOwnerLua(r.cur.world, so.name), L.CheckInt(1), L.ToBool(2)); err != nil {
			L.RaiseError("wpmu.keys.enable: %s", err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	}))
	return t
}

// dropKeys removes the key bindings of the script name (all worlds), or of every Lua script when
// name is "".
func (r *Runtime) dropKeys(name string) {
	reg, _ := r.keysReg()
	if reg == nil {
		return
	}
	reg.RemoveIf(func(o string) bool {
		if !strings.HasPrefix(o, "lua\x00") {
			return false
		}
		return name == "" || strings.HasSuffix(o, "\x00"+name)
	})
}

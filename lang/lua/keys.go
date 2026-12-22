// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"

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

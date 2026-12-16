// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/waypointmu/waypointmu/perm"
)

// wpmu.keys: a package binds a key chord to a function or to a typed command and gets an id back
// (keys.Registry; Mudlet's enableKey, disableKey, tempKey and killKey). It needs the input
// permission, as the player's typing does. A package's bindings go when its realm closes.
var keysAPI = []APIEntry{
	{"keys.bind", Sync, []string{"chord", "handler"}},
	{"keys.unbind", Sync, []string{"id"}},
	{"keys.enable", Sync, []string{"id", "on"}},
}

var errNoKeys = errors.New("key bindings are not available in this client")

func init() {
	API = append(API, keysAPI...)
	syncFns["keys.bind"] = func(r *Realm, a args) (any, error) { return r.keysBind(a) }
	syncFns["keys.unbind"] = func(r *Realm, a args) (any, error) {
		if err := r.check(perm.PlayerInput); err != nil {
			return nil, err
		}
		if r.rt.rs.o.Keys == nil {
			return nil, errNoKeys
		}
		return true, r.rt.rs.o.Keys.Unbind(keyOwner(r), int(a.num(0)))
	}
	syncFns["keys.enable"] = func(r *Realm, a args) (any, error) {
		if err := r.check(perm.PlayerInput); err != nil {
			return nil, err
		}
		if r.rt.rs.o.Keys == nil {
			return nil, errNoKeys
		}
		return true, r.rt.rs.o.Keys.Enable(keyOwner(r), int(a.num(0)), a.bool(1))
	}
}

// keyOwner names the realm's bindings in the registry: the world and the package.
func keyOwner(r *Realm) string {
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	return fmt.Sprintf("js\x00%s\x00%s", p.World, p.ID)
}

// keysBind is keys.bind(chord, handler): handler is a function, run on the engine loop when the
// chord is pressed, or a string, sent as a typed command through Options.KeyCommand. It returns
// the binding's id.
func (r *Realm) keysBind(a args) (any, error) {
	if err := r.check(perm.PlayerInput); err != nil {
		return nil, err
	}
	reg := r.rt.rs.o.Keys
	if reg == nil {
		return nil, errNoKeys
	}
	var act func()
	if cb, err := a.cb(1); err == nil {
		act = func() { _, _ = r.fire(callHandler, "keys.bind", cb) }
	} else {
		var text string
		if len(a) < 2 || json.Unmarshal(a[1], &text) != nil || text == "" {
			return nil, errors.New("keys.bind: the handler must be a function or a command")
		}
		send := r.rt.rs.o.KeyCommand
		if send == nil {
			return nil, errors.New("typed commands for key bindings are not available in this client")
		}
		world, owner := r.rt.world, r.owner.ID
		act = func() {
			if err := send(world, owner, text); err != nil && r.rt.rs.o.Log != nil {
				r.rt.rs.o.Log("warn", owner, "keys: "+err.Error())
			}
		}
	}
	return reg.Bind(keyOwner(r), a.str(0), act)
}

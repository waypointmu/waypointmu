// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"

	"github.com/waypointmu/waypointmu/keys"
)

// wpmu.keys: a script binds a key chord to a function or to a typed command and gets an id back
// (keys.Registry; Mudlet's enableKey, disableKey, tempKey and killKey). It needs the input
// permission, as the player's typing does (a pending permission asks the player first). A
// script's bindings go when it is unloaded (each engine drops them by Ctx.KeyOwner()).

var errNoKeys = errors.New("key bindings are not available in this client")

func keysRegistry(c Ctx) (*keys.Registry, error) {
	if err := c.Ask("input"); err != nil {
		return nil, err
	}
	reg := c.Hosts().Keys
	if reg == nil {
		return nil, errNoKeys
	}
	return reg, nil
}

func init() {
	Register(
		&Entry{Path: "keys.bind", Raise: true, Kind: Sync, Params: []Param{{Name: "chord", Type: "string"}, {Name: "handler", Type: "function"}}, Result: "number", Needs: nil, Effects: false,
			PermDoc: "input",
			Doc:     "Binds a key chord (e.g. \"Ctrl+Shift+F5\"; modifiers Ctrl, Alt, Shift, Meta) to a function, run on the engine loop, or to a command string, sent to the game through script aliases as if typed (a command string also needs the send permission). The number pad is Num0..Num9, NumAdd, NumSubtract, NumMultiply, NumDivide, NumDecimal, NumEnter, NumEqual. A binding works while its own world is in front (one made with no world, in every world). Returns the binding id. The most recent enabled binding of a chord wins a press; the head sends the key on only when no binding took it. Bindings go when the package's realm closes.",
			Handler: func(c Ctx, a Args) (any, error) {
				reg, err := keysRegistry(c)
				if err != nil {
					return nil, err
				}
				var act func()
				switch h := a.at(1).(type) {
				case Func:
					act = func() { _, _ = h.Call() }
				case string:
					if h == "" {
						return nil, errors.New("keys.bind: the handler must be a function or a command")
					}
					if err := c.Ask("send"); err != nil {
						return nil, err
					}
					send := c.Hosts().KeyCommand
					if send == nil {
						return nil, errors.New("typed commands for key bindings are not available in this client")
					}
					world := c.World()
					act = func() {
						if err := send(world, c.Owner(), h); err != nil {
							c.Log("warn", "keys: "+err.Error())
						}
					}
				default:
					return nil, errors.New("keys.bind: the handler must be a function or a command")
				}
				return reg.Bind(c.KeyOwner(), a.Str(0), act)
			}},
		&Entry{Path: "keys.unbind", Raise: true, Kind: Sync, Params: []Param{{Name: "id", Type: "number"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input",
			Doc:     "Removes a binding of the package.",
			Handler: func(c Ctx, a Args) (any, error) {
				reg, err := keysRegistry(c)
				if err != nil {
					return nil, err
				}
				return true, reg.Unbind(c.KeyOwner(), int(a.Num(0)))
			}},
		&Entry{Path: "keys.enable", Raise: true, Kind: Sync, Params: []Param{{Name: "id", Type: "number"}, {Name: "on", Type: "boolean"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input",
			Doc:     "Turns a binding of the package on or off.",
			Handler: func(c Ctx, a Args) (any, error) {
				reg, err := keysRegistry(c)
				if err != nil {
					return nil, err
				}
				on, _ := a.Bool(1)
				return true, reg.Enable(c.KeyOwner(), int(a.Num(0)), on)
			}},
	)
}

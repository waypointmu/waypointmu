// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "errors"

// wpmu.world.gplus(world?) and wpmu.world.control(world?): read-only state of a world's session.
// A world's script asks about its own world with no permission; an official client-level extension
// names a world and needs ui:worlds.

func ownOrNamedWorld(c Ctx, named, what string) (string, error) {
	world := c.World()
	switch {
	case c.ClientLevel():
		if err := c.Check("ui:worlds"); err != nil {
			return "", err
		}
		if named == "" {
			return "", errors.New(what + ": a client-level extension names the world")
		}
		return named, nil
	case named != "" && named != world:
		return "", WrapPermission("a world package sees its own world only")
	}
	return world, nil
}

func init() {
	Register(
		&Entry{Path: "world.gplus", Kind: Sync, Params: []Param{{Name: "world", Type: "string", Optional: true}}, Result: "object", PermDoc: "none for a package's own world; ui:worlds for a client-level extension naming a world", Doc: "Returns what GMCP+ presents in a world now: {active, layout (the assigned look's id or null), views: [{id, role}]}. A world package asks about its own world; a client-level extension names the world. gplus.changed fires when it changes.",
			Handler: func(c Ctx, a Args) (any, error) {
				f := c.Hosts().GPlus
				if f == nil {
					return nil, errors.New("GMCP+ state is not available in this client")
				}
				w, err := ownOrNamedWorld(c, a.Str(0), "world.gplus")
				if err != nil {
					return nil, err
				}
				if for1 := c.Hosts().GPlusFor; for1 != nil {
					return for1(w, c.Owner()), nil
				}
				return f(w), nil
			}},
		&Entry{Path: "world.control", Kind: Sync, Params: []Param{{Name: "world", Type: "string", Optional: true}}, Result: "object", PermDoc: "none", Doc: "Who controls the world's session now: {controller, mine} (the controller's label, and whether it is this client).",
			Handler: func(c Ctx, a Args) (any, error) {
				f := c.Hosts().Control
				if f == nil {
					return nil, errors.New("control state is not available in this client")
				}
				w, err := ownOrNamedWorld(c, a.Str(0), "world.control")
				if err != nil {
					return nil, err
				}
				return f(w), nil
			}},
	)
}

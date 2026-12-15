// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.world.gplus(world?): what GMCP+ presents in a world now, so a package that draws from base
// GMCP or MSDP can step aside where the game draws its own views. Read only:
//
//	{active: boolean, layout: string | null, views: [{id, role}]}
//
// A world's package asks about its own world with no permission; an official client-level
// extension names a world and needs ui:worlds. The event "gplus.changed" carries the same object
// plus {world}; it is raised in the world's session and, for those extensions, in the client's.

import (
	"errors"
	"fmt"
)

func init() {
	API = append(API, APIEntry{"world.gplus", Sync, []string{"world"}})
	syncFns["world.gplus"] = func(r *Realm, a args) (any, error) {
		f := r.rt.rs.o.GPlus
		if f == nil {
			return nil, errors.New("GMCP+ state is not available in this client")
		}
		world, named := r.rt.world, a.str(0)
		switch {
		case r.clientLevel():
			if _, err := r.needWorldsPerm(); err != nil {
				return nil, err
			}
			if named == "" {
				return nil, errors.New("world.gplus: a client-level extension names the world")
			}
			world = named
		case named != "" && named != world:
			return nil, fmt.Errorf("%w: a world package sees its own world only", errPermission)
		}
		return f(world), nil
	}
}

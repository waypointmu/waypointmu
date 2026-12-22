// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.world.control(world?): who controls a world's session now (docs/design/38), so a script can
// leave game effects to the controller. Read only:
//
//	{controller: string, mine: boolean}
//
// controller is the label the host gives the controller ("me" for this client, the relay's label,
// "" when the host cannot tell); mine says this client holds control (true as well when the client
// does not share sessions: it controls everything). A world's package asks about its own world
// with no permission; an official client-level extension names a world and needs ui:worlds. It is
// the same answer as control() and control_mine() in TF.

import (
	"errors"
	"fmt"
)

func init() {
	API = append(API, APIEntry{"world.control", Sync, []string{"world"}})
	syncFns["world.control"] = func(r *Realm, a args) (any, error) {
		f := r.rt.rs.o.Control
		if f == nil {
			return nil, errors.New("control state is not available in this client")
		}
		world, named := r.rt.world, a.str(0)
		switch {
		case r.clientLevel():
			if _, err := r.needWorldsPerm(); err != nil {
				return nil, err
			}
			if named == "" {
				return nil, errors.New("world.control: a client-level extension names the world")
			}
			world = named
		case named != "" && named != world:
			return nil, fmt.Errorf("%w: a world package sees its own world only", errPermission)
		}
		return f(world), nil
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// gplus.go: a relayed world's GMCP+ is presented by this computer (internal/engine gplusrelay.go);
// these hand the engine the link's side of it (waypointmu front/remote gplus.go).

import (
	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

func (l localScripts) GPlusJoin(world string, caps mux.Caps) { l.c.local.GPlusJoin(world, caps) }

func (l localScripts) GPlusSend(world, pkg, data string) (bool, error) {
	return l.c.local.GPlusSend(world, pkg, data)
}

func (l localScripts) OfferFetch(world string) mpkg.RelayFetch { return l.c.local.OfferFetch(world) }

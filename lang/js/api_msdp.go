// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"

	"github.com/waypointmu/waypointmu/perm"
)

// wpmu.msdp: the variables the world's game reports over MSDP. Reading them takes what reading a
// GMCP package of that name takes (gmcp:MSDP), which a package has in its own world.

// wpmu.gmcp.replayed(name): the value held under name arrived before this package started (a
// reload, an update), so what reads the tree as it starts can tell old messages from new ones.

func init() {
	API = append(API, APIEntry{"gmcp.replayed", Sync, []string{"name"}})
	syncFns["gmcp.replayed"] = func(r *Realm, a args) (any, error) {
		g := r.rt.rs.o.GMCP
		return g != nil && g.Replayed(r.session(), a.str(0), r.gmcpMark), nil
	}
}

func (r *Realm) msdpGet(a args) (any, error) {
	if err := r.check(perm.GMCP("MSDP")); err != nil {
		return nil, err
	}
	g := r.rt.rs.o.GMCP
	if g == nil {
		return nil, nil
	}
	vars := g.MSDP(r.session())
	if name := a.str(0); name != "" {
		return vars[name], nil
	}
	return vars, nil
}

func (r *Realm) msdpOn(a args) (any, error) {
	if err := r.check(perm.GMCP("MSDP")); err != nil {
		return nil, err
	}
	g := r.rt.rs.o.GMCP
	if g == nil {
		return nil, errors.New("MSDP is not available")
	}
	cb, err := a.cb(0)
	if err != nil {
		return nil, err
	}
	cancel := g.OnMSDP(r.session(), func(name string, value any) {
		if !r.closed && !r.off {
			_, _ = r.fire(callHandler, "event msdp", cb, name, value)
		}
	})
	r.nextSub++
	h := r.nextSub
	r.subs[h] = cancel
	return h, nil
}

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"strings"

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

// msdpSend is wpmu.msdp.send(name, value): one MSDP variable to the game. It takes the permission
// wpmu.gmcp.send takes for the MSDP protocol (gmcp:MSDP, as msdp.get and msdp.on do). value is any
// JSON value; a string, a number, or an object or array for an MSDP table. It rejects with "MSDP is
// not available" when the game has not negotiated MSDP.
func (r *Realm) msdpSend(a args) (any, error) {
	if err := r.check(perm.GMCP("MSDP")); err != nil {
		return nil, err
	}
	g := r.rt.rs.o.GMCP
	if g == nil {
		return nil, errors.New("MSDP is not available")
	}
	var value any
	if len(a) > 1 {
		if raw := strings.TrimSpace(string(a[1])); raw != "" && raw != "null" {
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				return nil, err
			}
		}
	}
	return nil, g.SendMSDP(r.session(), a.str(0), value)
}

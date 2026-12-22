// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/perm"
)

// A per-session GMCP namespace claim that delivers each message as it arrives (not merged into the
// GMCP tree), and the hashing and base64 decoding a script needs to check what arrived that way.
var claimAPI = []APIEntry{
	{"gmcp.claim", Sync, []string{"prefix", "fn"}},
	{"gmcp.release", Sync, []string{"handle"}},
}

func init() {
	API = append(API, claimAPI...)
	fns := map[string]syncFn{
		// gmcp.claim(prefix, fn): fn(pkg, data) for every message of this world's session whose
		// package the prefix covers. Returns a handle for gmcp.release.
		"gmcp.claim": func(r *Realm, a args) (any, error) {
			prefix := a.str(0)
			if err := r.check(perm.GMCP(prefix)); err != nil {
				return nil, err
			}
			g := r.rt.rs.o.GMCP
			if g == nil {
				return nil, errors.New("GMCP is not available")
			}
			cb, err := a.cb(1)
			if err != nil {
				return nil, err
			}
			release, err := g.ClaimSession(r.session(), prefix, func(m gmcp.Message) {
				_, _ = r.fire(callHandler, "gmcp "+m.Package, cb, m.Package, m.Data)
			})
			if err != nil {
				return nil, err
			}
			r.nextSub++
			h := r.nextSub
			r.subs[h] = release
			return h, nil
		},
		"gmcp.release": func(r *Realm, a args) (any, error) { r.unsubscribe(int(a.num(0))); return nil, nil },
	}
	for k, v := range fns {
		syncFns[k] = v
	}
}

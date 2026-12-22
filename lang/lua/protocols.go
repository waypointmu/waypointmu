// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// wpmu.gmcp.supports and wpmu.msdp, as in JavaScript.

import (
	"github.com/waypointmu/waypointmu/gmcp"
)

func (r *Runtime) gmcpState() *gmcp.State { return r.opts.GMCP }

func (r *Runtime) protocolSession() string {
	if r.opts.Session != nil {
		return r.opts.Session(r.cur.world)
	}
	return r.cur.world
}

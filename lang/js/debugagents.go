// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "github.com/itsnotyoutoday/waypointmu/debug"

// DebugAgents keeps one JS agent per world's JS runtime in step with the runtimes
// (docs/design/24-execution-contexts.md, section 3.6). Runtimes come and go (a world connects,
// packages reload, /scripts off), so a client calls Sync on its engine loop whenever that may have
// happened, and before serving the debugger. The zero value is ready; use it on the loop only.
// Each binding keeps its own agents (lang/tf and lang/lua have a DebugAgents too) so no binding
// imports another; the client, above the bindings, syncs all three.
type DebugAgents struct {
	srv *debug.Server
	m   map[string]*DebugAgent
}

// Sync makes the agents match rs's runtimes under srv. A nil srv does nothing; a nil rs drops
// every agent.
func (a *DebugAgents) Sync(srv *debug.Server, rs *Runtimes) {
	if srv == nil {
		return
	}
	if a.srv != srv {
		a.Close()
		a.srv = srv
	}
	if a.m == nil {
		a.m = map[string]*DebugAgent{}
	}
	seen := map[string]bool{}
	if rs != nil {
		for _, w := range rs.Names() {
			rt, _ := rs.Lookup(w)
			if rt == nil {
				continue
			}
			seen[w] = true
			if ag := a.m[w]; ag != nil && ag.Runtime() == rt {
				continue
			} else if ag != nil {
				ag.Close()
			}
			a.m[w] = NewDebugAgent(rt, debug.ContextID(w), srv)
		}
	}
	for w, ag := range a.m {
		if !seen[w] {
			ag.Close()
			delete(a.m, w)
		}
	}
}

// Agent is world w's agent (nil when none).
func (a *DebugAgents) Agent(w string) *DebugAgent { return a.m[w] }

// Close unregisters every agent.
func (a *DebugAgents) Close() {
	for w, ag := range a.m {
		ag.Close()
		delete(a.m, w)
	}
}

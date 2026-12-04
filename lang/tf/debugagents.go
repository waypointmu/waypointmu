// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/debug"
)

// DebugAgents keeps the TF agent (docs/design/24-execution-contexts.md, section 3.6) in step with
// the client's interpreter: a client calls Sync on its engine loop whenever the interpreter may
// have changed, and before serving the debugger. The zero value is ready; use it on the loop only.
// Each binding keeps its own agents (lang/lua and lang/js have a DebugAgents too) so no binding
// imports another; the client, above the bindings, syncs all three.
type DebugAgents struct {
	srv *debug.Server
	in  *gtfparser.Interp
	ag  *DebugAgent
}

// Sync makes the agent match in under srv. A nil srv does nothing; a nil in drops the agent.
func (a *DebugAgents) Sync(srv *debug.Server, in *gtfparser.Interp) {
	if srv == nil {
		return
	}
	if a.srv != srv {
		a.Close()
		a.srv = srv
	}
	if in == a.in {
		return
	}
	if a.ag != nil {
		a.ag.Close()
		a.ag = nil
	}
	a.in = in
	if in != nil {
		a.ag = NewDebugAgent(in, srv)
	}
}

// Agent is the current agent (nil when none).
func (a *DebugAgents) Agent() *DebugAgent { return a.ag }

// Close unregisters the agent.
func (a *DebugAgents) Close() {
	if a.ag != nil {
		a.ag.Close()
		a.ag = nil
	}
	a.in = nil
}

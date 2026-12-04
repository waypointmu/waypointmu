// SPDX-License-Identifier: GPL-3.0-or-later

// Package debugsync keeps a client's debugger agents (docs/design/24-execution-contexts.md,
// section 3.6) in step with its runtimes: one TF agent for the interpreter, one Lua agent per
// world's Lua runtime ("" is the user's global state) and one JS agent per world's JS runtime.
// Runtimes come and go (a world connects, scripts reload, /scripts off), so a client calls Sync
// on its engine loop whenever that may have happened, and before serving the debugger.
package debugsync

import (
	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/lang/js"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/lang/tf"
)

// Agents are a client's agents. The zero value is ready; use it on the engine loop only.
type Agents struct {
	srv *debug.Server
	tf  *tf.DebugAgent
	in  *gtfparser.Interp
	lua map[string]*lua.DebugAgent
	js  map[string]*js.DebugAgent
}

// Sync makes the agents match the runtimes. Any argument may be nil (that language is not
// running). in is the TF interpreter; luaWorlds and jsRS the Lua and JS runtimes.
func (a *Agents) Sync(srv *debug.Server, in *gtfparser.Interp, luaWorlds *lua.Worlds, jsRS *js.Runtimes) {
	if srv == nil {
		return
	}
	if a.srv != srv {
		a.Close()
		a.srv = srv
	}
	if a.lua == nil {
		a.lua, a.js = map[string]*lua.DebugAgent{}, map[string]*js.DebugAgent{}
	}
	if in != a.in {
		if a.tf != nil {
			a.tf.Close()
			a.tf = nil
		}
		a.in = in
		if in != nil {
			a.tf = tf.NewDebugAgent(in, srv)
		}
	}
	seen := map[string]bool{}
	if luaWorlds != nil {
		for _, w := range append([]string{""}, luaWorlds.Names()...) {
			rt, ok := luaWorlds.Lookup(w)
			if !ok || rt.Closed() || seen[w] {
				continue
			}
			seen[w] = true
			if ag := a.lua[w]; ag != nil && ag.Runtime() == rt {
				continue
			} else if ag != nil {
				ag.Close()
			}
			a.lua[w] = lua.NewDebugAgent(rt, debug.ContextID(w), srv)
		}
	}
	for w, ag := range a.lua {
		if !seen[w] {
			ag.Close()
			delete(a.lua, w)
		}
	}
	seen = map[string]bool{}
	if jsRS != nil {
		for _, w := range jsRS.Names() {
			rt, _ := jsRS.Lookup(w)
			seen[w] = true
			if ag := a.js[w]; ag != nil && ag.Runtime() == rt {
				continue
			} else if ag != nil {
				ag.Close()
			}
			a.js[w] = js.NewDebugAgent(rt, debug.ContextID(w), srv)
		}
	}
	for w, ag := range a.js {
		if !seen[w] {
			ag.Close()
			delete(a.js, w)
		}
	}
}

// Close unregisters every agent.
func (a *Agents) Close() {
	if a.tf != nil {
		a.tf.Close()
		a.tf = nil
	}
	a.in = nil
	for w, ag := range a.lua {
		ag.Close()
		delete(a.lua, w)
	}
	for w, ag := range a.js {
		ag.Close()
		delete(a.js, w)
	}
}

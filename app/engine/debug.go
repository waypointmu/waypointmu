// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
)

// The debug protocol (waypointmu docs/design/24-execution-contexts.md, section 3): the engine has
// a debug.Server whose streams are the DevTools hub's and whose "Stop this script" is the loop's
// watchdog, and debugger agents (each binding's DebugAgents) kept in step with the TF interpreter
// and the Lua and JS runtimes. DevTools' Sources panel is its client (the app's debugroute).

// Debug is the engine's debug server. Safe from any goroutine.
func (e *Engine) Debug() *debug.Server { return e.dbg }

func (e *Engine) initDebug() {
	e.dbg = debug.NewServer(debug.Options{
		Run:      e.debugRun,
		Hub:      e.dt,
		Watchdog: e.loop.Watchdog(),
		Contexts: e.ctx.cs, // which context is running (contexts.go)
		// Policy nil: only the local user (this window) may debug; the GUI serves no heads
	})
	// the TF agent now, before the library loads; Lua agents come with their runtimes, before
	// their scripts load (luaRuntime), so the sources are kept for Sources
	e.syncDebug()
}

// debugRun runs a protocol command's work on the loop, the agents brought up to date first (a
// world may have connected, a runtime started or closed since the last command). Inline when
// already on the loop, as debug.Options.Run must.
func (e *Engine) debugRun(f func()) error {
	e.dbgUsed.Store(true)
	return e.Do(func() {
		e.syncDebug()
		f()
	})
}

// syncDebug makes the debugger agents match the runtimes. On the loop.
func (e *Engine) syncDebug() {
	if e.dbg == nil {
		return
	}
	var lw *lua.Worlds
	var rs *js.Runtimes
	if e.sc != nil {
		lw, rs = e.sc.lua, e.sc.rs
	}
	e.dbgTF.Sync(e.dbg, e.in)
	e.dbgLua.Sync(e.dbg, lw)
	e.dbgJS.Sync(e.dbg, rs)
}

// syncDebugIfUsed keeps the agents current after a unit of work once a debugger has been used (a
// JS world runtime starts deep inside many calls; tracing it needs its agent at once).
func (e *Engine) syncDebugIfUsed() {
	if e.dbgUsed.Load() {
		e.syncDebug()
	}
}

// DebugConnect opens a debug session as the local user; send gets every answer and event and must
// not block. Serve its commands off the loop (debug.Session.Handle waits for the loop).
func (e *Engine) DebugConnect(name string, send func(debug.Message)) (*debug.Session, error) {
	e.dbgUsed.Store(true)
	return e.dbg.Connect(debug.Principal{Role: debug.RoleLocal, Name: name}, send)
}

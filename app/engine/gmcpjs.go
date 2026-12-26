// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// gmcpjs.go: GMCP messages reach wpmu.gmcp.on. The GMCP state raises "gmcp.<Package>" for each
// message once its tree is updated, on the event bus Lua and JavaScript share. (Lua's
// wpmu.on("gmcp", fn) is fed by gmcpFeed.)

// gmcpEmitter is the gmcp.State's Emitter.
type gmcpEmitter struct{ e *Engine }

func (g gmcpEmitter) Emit(session, name string, args ...any) {
	sc := g.e.sc
	if sc == nil || sc.bus == nil {
		return
	}
	// someone may be listening: a Lua state, or the JavaScript runtimes (a disabled language's
	// state is closed, and its listeners with it)
	if !g.e.luaActive(session) && (sc.rs == nil || g.e.jsDisabled(session)) {
		return
	}
	sc.bus.Raise(session, name, args...)
}

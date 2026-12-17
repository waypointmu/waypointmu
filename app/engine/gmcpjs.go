// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// gmcpjs.go: GMCP messages reach a world's JavaScript. The GMCP state raises "gmcp.<Package>" for
// each message once its tree is updated; wpmu.gmcp.on listens for that on the event bus. (Lua hears
// GMCP through luaEvent in gmcpFeed.)

// gmcpEmitter is the gmcp.State's Emitter.
type gmcpEmitter struct{ e *Engine }

func (g gmcpEmitter) Emit(session, name string, args ...any) {
	sc := g.e.sc
	if sc == nil || sc.bus == nil || sc.rs == nil || g.e.jsDisabled(session) {
		return
	}
	sc.bus.Raise(session, name, args...)
}

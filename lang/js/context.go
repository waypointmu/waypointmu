// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "github.com/itsnotyoutoday/waypointmu/core"

// Execution contexts (docs/design/24-execution-contexts.md, phase P2). With SetContexts each
// world's runtime runs its realms' calls inside the world's context ("world:<name>", shared with
// the world's Lua state; "user" for world ""). A realm only ever acts on its own world, so the JS
// binding names no other world for the port to refuse. While contexts are inline (P2) calls run
// where they are made, as before.

// SetContexts gives runtimes created from now on their context in cs (nil: none).
func (rs *Runtimes) SetContexts(cs *core.Contexts) { rs.cs = cs }

// Context is the world runtime's context (nil when it has none).
func (rt *Runtime) Context() *core.Context { return rt.ctx }

func (rs *Runtimes) openContext(rt *Runtime) {
	if rs.cs == nil {
		return
	}
	if rt.world == "" {
		rt.ctx = rs.cs.Open(core.KindUser, "")
	} else {
		rt.ctx = rs.cs.Open(core.KindWorld, rt.world)
	}
}

func (rt *Runtime) releaseContext() {
	if rt.ctx != nil && rt.rs.cs != nil {
		rt.rs.cs.Release(rt.ctx)
		rt.ctx = nil
	}
}

// enter marks the world's context as running for one realm call.
func (rt *Runtime) enter() core.ContextEntry {
	if rt.ctx == nil {
		return core.ContextEntry{}
	}
	return rt.ctx.Enter()
}

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

// Execution contexts (docs/design/24-execution-contexts.md, phase P2). With SetContexts each
// world's runtime runs its realms' calls inside the world's context ("world:<name>", shared with
// the world's Lua state; "user" for world ""). A realm only ever acts on its own world: no JS
// function takes a world (the session, GMCP, CMCP, input, UI, items and events are all the
// realm's world's), and wpmu.tf.eval is the user's only, so a world package's realm is confined
// to its world by construction (docs/design/25 3.5, 7.1). What the port adds (phase F) is the
// exclusion of a world from a package's activation (core.ContextsOptions.Excluded; 25 7.4): a
// package's realm in an excluded world is refused every call, its load included, so the world's
// events never reach it. While contexts are inline (P2) calls run where they are made, as before.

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

// excluded refuses the realm's calls when its world is excluded from its package's activation
// (the port's CheckExcluded with the package's owner, "pkg:<id>"). The user's own realms are
// never excluded.
func (r *Realm) excluded() error {
	ctx := r.rt.ctx
	if ctx == nil || r.rt.world == "" || r.owner.Kind == perm.User {
		return nil
	}
	return ctx.Port().CheckExcluded("pkg:"+r.owner.ID, r.rt.world)
}

// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// Execution contexts (docs/design/24-execution-contexts.md, phase P2). A Runtime given a context
// (SetContext, or Worlds.SetContexts) runs every call inside it: the call is accounted to the
// context, and targets its scripts name go through the context's MainPort. While contexts are
// inline (P2) nothing else changes: calls run where they are made, as before.

// SetContext makes c the context the runtime's calls run in (nil: none). confined says which
// script owners (a package, plugin or script name) are confined to the context's world: a send,
// echo or wpmu.tf naming another world is refused for them at the port (core.ErrOtherWorld),
// before perm is asked (docs/design/25 3.5). Nil confines no one, so a world's user scripts keep
// reaching other worlds until their own context is theirs (doc 25 phase F decides who is
// confined).
func (r *Runtime) SetContext(c *core.Context, confined func(owner string) bool) {
	r.ctx = c
	r.confined = confined
	r.owned.Own(c)
}

// Context is the runtime's context (nil when it has none).
func (r *Runtime) Context() *core.Context { return r.ctx }

// enterContext marks the runtime's context as running for one call. The zero entry's Exit does
// nothing.
func (r *Runtime) enterContext() core.ContextEntry {
	if r.ctx == nil {
		return core.ContextEntry{}
	}
	if core.CtxCheck {
		r.owned.CheckOwner(r.ctx.Loop())
	}
	return r.ctx.Enter()
}

// checkTarget is the port's world check for the running call's owner naming world.
func (r *Runtime) checkTarget(world string) error {
	if r.ctx == nil || r.confined == nil || !r.confined(r.cur.owner) {
		return nil
	}
	err := r.ctx.Port().CheckWorld(world)
	if err != nil && strings.EqualFold(world, r.host.WorldName(r.ctx.World())) {
		return nil // the world's display name for its id
	}
	return err
}

// SetContexts gives each world's runtime its context in cs: "world:<name>" for a world, "user"
// for the runtime of world "" (the user's global scripts). Runtimes created before keep running
// without one until they are closed. confined is passed to every runtime's SetContext. Nil cs
// turns contexts off for new runtimes.
func (w *Worlds) SetContexts(cs *core.Contexts, confined func(world, owner string) bool) {
	w.cs = cs
	w.confined = confined
}

func (w *Worlds) openContext(world string, r *Runtime) {
	if w.cs == nil {
		return
	}
	var c *core.Context
	if world == "" {
		c = w.cs.Open(core.KindUser, "")
	} else {
		c = w.cs.Open(core.KindWorld, world)
	}
	var confined func(string) bool
	if f := w.confined; f != nil {
		confined = func(owner string) bool { return f(world, owner) }
	}
	r.SetContext(c, confined)
}

func (w *Worlds) releaseContext(r *Runtime) {
	if w.cs != nil && r.ctx != nil {
		w.cs.Release(r.ctx)
	}
}

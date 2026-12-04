// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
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
// before perm is asked (docs/design/25 3.5), and wpmu.tf is refused to them outright (TF could
// name any world). Nil confines no one. The clients pass mpkg.Confined (doc 25 phase F): every
// package in a world context is confined, the user's own scripts never are. Exclusions
// (core.ContextsOptions.Excluded) apply to every owner, confined or not.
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

// checkTarget is the port's world check for the running call's owner naming world: a world the
// owner's activation excludes is refused to everyone (core.ErrExcludedWorld; 25 7.4), another
// world to a confined owner (core.ErrOtherWorld; 25 3.5, 7.1).
func (r *Runtime) checkTarget(world string) error {
	if r.ctx == nil {
		return nil
	}
	if err := r.ctx.Port().CheckExcluded(r.cur.owner, world); err != nil {
		return err
	}
	if !r.isConfined() {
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

// isConfined reports whether the running call's owner is confined to the context's world (the
// confined hook of SetContext): a world-scoped package, never the user's own scripts.
func (r *Runtime) isConfined() bool {
	return r.ctx != nil && r.confined != nil && r.confined(r.cur.owner)
}

// errTFConfined: TF has the user's whole power (/send -w to any world, /sh), so a confined owner
// may not run it at all (tf:eval is Client reach, never a world package's; 25 3.2, 7.1).
var errTFConfined = errors.New("wpmu.tf is only for your own scripts: a package confined to its world may not run TF")

// excludedCall reports whether a call of owner acting for world must not run: world is excluded
// from the owner's activation, so its events are not delivered to it (25 7.4).
func (r *Runtime) excludedCall(owner, world string) error {
	if r.ctx == nil || world == "" {
		return nil
	}
	return r.ctx.Port().CheckExcluded(owner, world)
}

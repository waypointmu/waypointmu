// SPDX-License-Identifier: GPL-3.0-or-later

package core

import "fmt"

// The runtime checks of the context boundary (24 section 2.4), compiled in with -tags ctxcheck:
//
//   - Context.Enter from inside another context is a synchronous call, allowed only from a lower
//     rank into a higher one (or into itself);
//   - Loop.Do called from inside a context running on that loop is a context waiting on main:
//     ErrContextWait;
//   - an Owned value used from inside a context other than its owner panics.

// checkEnter panics when the context running now (prev, nil for main) may not call into c
// synchronously.
func checkEnter(prev, c *Context) {
	if prev == nil || prev == c || prev.rank < c.rank {
		return
	}
	panic(fmt.Sprintf("ctxcheck: %s (rank %d) called into %s (rank %d) synchronously", prev.ID(), prev.rank, c.ID(), c.rank))
}

// Owned records which context owns a value (a runtime, a registry, a store). Embed it, call Own
// when the value is given to its context, and CheckOwner at its entry points: with -tags ctxcheck
// a use from inside another context panics; without the tag both are no-ops.
type Owned struct {
	owner *Context
}

// Own makes c the owner.
func (o *Owned) Own(c *Context) {
	if CtxCheck {
		o.owner = c
	}
}

// Owner is the owning context (nil without -tags ctxcheck or before Own).
func (o *Owned) Owner() *Context { return o.owner }

// CheckOwner panics (ctxcheck builds) when a context other than the owner, or one that may not
// call into it, is running on l now. Main itself (no context running) may use any value: that
// is how inline contexts are driven.
func (o *Owned) CheckOwner(l *Loop) {
	if !CtxCheck || o.owner == nil || l == nil {
		return
	}
	cur := l.cur
	if cur == nil || cur == o.owner || cur.rank < o.owner.rank {
		return
	}
	panic(fmt.Sprintf("ctxcheck: %s used a value owned by %s", cur.ID(), o.owner.ID()))
}

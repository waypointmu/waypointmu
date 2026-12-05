// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"context"
	"fmt"
	"sync/atomic"
)

// MainPort is a context's only way to main (24 section 2.4): it posts and requests, and never
// waits. A world context's port carries its own world's targets only: a call naming another world
// is refused here, before perm is asked (25 section 3.5).
//
// While the contexts are inline (P2) a port delivers synchronously when its context is running on
// the main loop: Post runs fn at once and Request answers before it returns, so every effect lands
// in the same order as before the boundary. Off the main goroutine (P3) Post queues on main under
// the context's Source and the reply of a Request is posted back into the context.
type MainPort struct {
	c *Context
}

// Context is the port's context.
func (p *MainPort) Context() *Context { return p.c }

// World is the only world the port reaches ("" for a context that is not a world's).
func (p *MainPort) World() string { return p.c.World() }

// CheckWorld reports whether the context may name world as a target (a send, an echo, a session,
// a TF line): a world context only its own world ("" meaning its own), every other context any
// world. The error wraps ErrOtherWorld.
func (p *MainPort) CheckWorld(world string) error {
	c := p.c
	if name := c.Name(); c.kind != KindWorld || world == "" || world == name || c.cs.o.SameWorld(name, world) {
		return nil
	}
	return fmt.Errorf("%w (%s may not reach %q)", ErrOtherWorld, c.ID(), world)
}

// CheckExcluded reports whether owner (a package's runtime owner) may name world as a target or
// receive its events: not when the user excluded the world from the package's activation
// (ContextsOptions.Excluded; 25 sections 1.1, 7.4), whatever context it runs in. The error wraps
// ErrExcludedWorld.
func (p *MainPort) CheckExcluded(owner, world string) error {
	ex := p.c.cs.o.Excluded
	if ex == nil || owner == "" || world == "" || !ex(owner, world) {
		return nil
	}
	return fmt.Errorf("%w (%s may not reach %q)", ErrExcludedWorld, owner, world)
}

// CheckContext reports whether the context may post to the context with id: a world context may
// not reach another world's context (24 section 2.4: world A to world B is not possible; route
// through a global extension).
func (p *MainPort) CheckContext(id string) error {
	k, name := ParseContextID(id)
	if p.c.kind == KindWorld && k == KindWorld {
		return p.CheckWorld(name)
	}
	return nil
}

// onMain reports whether the port delivers synchronously: its context is inline, so its bindings
// are running on main's loop goroutine (a port is used only from its context's goroutine).
func (p *MainPort) onMain() bool { return p.c.Inline() }

// Post runs fn on main, in the order of the context's posts.
func (p *MainPort) Post(fn func()) {
	if p.onMain() {
		fn()
		return
	}
	p.c.cs.main.Post(p.c.src, fn)
}

// Send is Post after CheckWorld(world): the shape of every effect on a world (a send, an echo).
func (p *MainPort) Send(world string, fn func()) error {
	if err := p.CheckWorld(world); err != nil {
		return err
	}
	p.Post(fn)
	return nil
}

// PostTo hands fn to the context with id, through main.
func (p *MainPort) PostTo(id string, fn func()) error {
	if err := p.CheckContext(id); err != nil {
		return err
	}
	c, ok := p.c.cs.Get(id)
	if !ok {
		return ErrContextClosed
	}
	if p.onMain() && c.Inline() {
		c.Run(fn)
		return nil
	}
	p.c.cs.main.Post(p.c.src, func() { c.Post(fn) })
	return nil
}

// Request runs fn on main and hands its answer to reply in the context: at once while inline,
// otherwise posted back. When main has not answered within the request timeout (5 s by default)
// reply gets ErrRequestTimeout, and a late answer is dropped. reply runs exactly once.
func (p *MainPort) Request(fn func() (any, error), reply func(any, error)) {
	if p.onMain() {
		v, err := fn()
		reply(v, err)
		return
	}
	c := p.c
	var done atomic.Bool
	answer := func(v any, err error) {
		if done.CompareAndSwap(false, true) {
			c.Post(func() { reply(v, err) })
		}
	}
	t := c.cs.main.After(c.cs.o.RequestTimeout, func() { answer(nil, ErrRequestTimeout) })
	c.cs.main.Post(c.src, func() {
		v, err := fn()
		c.cs.main.Stop(t)
		answer(v, err)
	})
}

// Handle is the context's handle on the context with id, for synchronous queries into a context
// of a higher rank only.
func (p *MainPort) Handle(id string) (ContextHandle, error) {
	if err := p.CheckContext(id); err != nil {
		return ContextHandle{}, err
	}
	c, ok := p.c.cs.Get(id)
	if !ok {
		return ContextHandle{}, ErrContextClosed
	}
	return p.c.Handle(c)
}

// Do is what a wait on main would be: a context never waits on main, so it is always refused
// (ErrContextWait). It exists so the rule has a name in the API; use Request.
func (p *MainPort) Do(context.Context, func()) error {
	return fmt.Errorf("%w: %s waiting on main; use Request", ErrContextWait, p.c.ID())
}

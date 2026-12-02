// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import "github.com/itsnotyoutoday/waypointmu/core"

// Guard runs a handler under its language's call limits. kind is Alias for typed-input handlers
// (their own deadline) and Handler-class for everything else. It reports whether the call was
// interrupted at its hard limit.
type Guard interface {
	Call(lang string, kind Kind, world, name string, fn func()) (interrupted bool)
}

// NoGuard runs every handler without limits (tests, or a client with no script languages).
type NoGuard struct{}

func (NoGuard) Call(_ string, _ Kind, _, _ string, fn func()) bool { fn(); return false }

// WatchdogGuard applies core.ScriptLimits through core.Watchdog. TF is exempt: TinyFugue has no
// wall clock, only gtfparser's max_iter and max_recur (decision C7).
type WatchdogGuard struct {
	W *core.Watchdog
	// Limits returns the limits for a world (global merged with the world's override). nil uses
	// core.DefaultScriptLimits.
	Limits func(world string) core.ScriptLimits
	// Interrupt returns the thread-safe interrupt function of a language's runtime for a world
	// (QuickJS's interrupt flag, a cancel func for gopher-lua). nil, or a nil result, means the
	// call is timed and logged but cannot be stopped.
	Interrupt func(lang, world string) func()
}

func (g WatchdogGuard) Call(lang string, kind Kind, world, name string, fn func()) bool {
	if lang == LangTF || g.W == nil {
		fn()
		return false
	}
	lim := core.DefaultScriptLimits()
	if g.Limits != nil {
		lim = g.Limits(world)
	}
	set := lim.CallLimits()
	cl := set.Handler
	if kind == Alias {
		cl = set.Alias
	}
	var interrupt func()
	if g.Interrupt != nil {
		interrupt = g.Interrupt(lang, world)
	}
	call := g.W.Begin(lang+":"+name, cl, interrupt, nil)
	fn()
	return call.End()
}

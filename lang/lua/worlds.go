// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sort"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// Worlds owns one Runtime, and so one Lua state, per world (docs/design/07-lua-mudlet.md,
// section 1): a world's state never holds another world's tables, so a package cannot reach
// another world by construction. Inside a state each script or package runs in its own
// environment (see scriptEnv). Worlds is loop-owned like the runtimes it holds.
type Worlds struct {
	host     func(world string) Host
	opts     Options
	m        map[string]*Runtime
	global   core.ScriptLimits            // the user's settings (zero fields: defaults)
	override map[string]core.ScriptLimits // per-world overrides (zero fields: inherit)

	cs       *core.Contexts // execution contexts (context.go); nil: none
	confined func(world, owner string) bool
}

// NewWorlds returns an empty set. host gives the Host for a world's runtime; opts apply to all.
func NewWorlds(host func(world string) Host, opts Options) *Worlds {
	return &Worlds{host: host, opts: opts, m: map[string]*Runtime{}, global: opts.Script,
		override: map[string]core.ScriptLimits{}}
}

// SetLimits sets the global script limits (the user's settings) and applies them, merged with
// each world's override, to every runtime.
func (w *Worlds) SetLimits(global core.ScriptLimits) {
	w.global = global
	for name, r := range w.m {
		r.SetScriptLimits(w.Limits(name))
	}
}

// SetWorldLimits sets world's override (zero fields inherit the global settings) and applies it
// to the world's runtime if it has one. A zero override removes it.
func (w *Worlds) SetWorldLimits(world string, override core.ScriptLimits) {
	if override == (core.ScriptLimits{}) {
		delete(w.override, world)
	} else {
		w.override[world] = override
	}
	if r, ok := w.m[world]; ok {
		r.SetScriptLimits(w.Limits(world))
	}
}

// Limits returns the limits world's runtime applies: defaults, then the global settings, then
// the world's override.
func (w *Worlds) Limits(world string) core.ScriptLimits {
	return core.DefaultScriptLimits().Merge(w.global).Merge(w.override[world])
}

// Get returns world's runtime, creating it on first use (when the world's first Lua script or
// package loads).
func (w *Worlds) Get(world string) *Runtime {
	if r, ok := w.m[world]; ok {
		return r
	}
	o := w.opts
	o.Script = w.Limits(world)
	r := New(w.host(world), o)
	w.openContext(world, r)
	w.m[world] = r
	return r
}

// Lookup returns world's runtime if it has one.
func (w *Worlds) Lookup(world string) (*Runtime, bool) {
	r, ok := w.m[world]
	return r, ok
}

// Names lists the worlds that have a runtime, sorted.
func (w *Worlds) Names() []string {
	out := make([]string, 0, len(w.m))
	for k := range w.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Close closes world's runtime (its timers stop, its state is released) and forgets it.
func (w *Worlds) Close(world string) {
	if r, ok := w.m[world]; ok {
		r.Close()
		w.releaseContext(r)
		delete(w.m, world)
	}
}

// CloseAll closes every runtime.
func (w *Worlds) CloseAll() {
	for k := range w.m {
		w.Close(k)
	}
}

// Rename moves world's runtime (its Lua state keeps running: triggers, timers, tables) and its
// limits override to newName, giving the runtime the Host for the new name. The world's execution
// context is shared with its JS runtime: the client renames it once (core.Contexts.RenameWorld).
// It reports false when newName has a runtime of its own.
func (w *Worlds) Rename(world, newName string) bool {
	if world == newName {
		return true
	}
	if _, taken := w.m[newName]; taken {
		return false
	}
	if o, ok := w.override[world]; ok {
		delete(w.override, world)
		w.override[newName] = o
	}
	r, ok := w.m[world]
	if !ok {
		return true
	}
	delete(w.m, world)
	w.m[newName] = r
	r.host = w.host(newName)
	if f := w.confined; f != nil && r.confined != nil {
		r.confined = func(owner string) bool { return f(newName, owner) }
	}
	if r.cur.world == world {
		r.cur.world = newName
	}
	return true
}

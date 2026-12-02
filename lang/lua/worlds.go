// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "sort"

// Worlds owns one Runtime, and so one Lua state, per world (docs/design/07-lua-mudlet.md,
// section 1): a world's state never holds another world's tables, so a package cannot reach
// another world by construction. Inside a state each script or package runs in its own
// environment (see scriptEnv). Worlds is loop-owned like the runtimes it holds.
type Worlds struct {
	host func(world string) Host
	opts Options
	m    map[string]*Runtime
}

// NewWorlds returns an empty set. host gives the Host for a world's runtime; opts apply to all.
func NewWorlds(host func(world string) Host, opts Options) *Worlds {
	return &Worlds{host: host, opts: opts, m: map[string]*Runtime{}}
}

// Get returns world's runtime, creating it on first use (when the world's first Lua script or
// package loads).
func (w *Worlds) Get(world string) *Runtime {
	if r, ok := w.m[world]; ok {
		return r
	}
	r := New(w.host(world), w.opts)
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
		delete(w.m, world)
	}
}

// CloseAll closes every runtime.
func (w *Worlds) CloseAll() {
	for k := range w.m {
		w.Close(k)
	}
}

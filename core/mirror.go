// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"sync/atomic"
	"time"
)

// Mirror is a frozen value published by its owner and read from anywhere (24 section 2.3): the
// owner replaces the pointer on change, readers load it. A published value must never be changed
// again; publish a new one.
type Mirror[T any] struct {
	p   atomic.Pointer[T]
	ver atomic.Uint64
}

// Publish makes v the current value.
func (m *Mirror[T]) Publish(v *T) {
	m.p.Store(v)
	m.ver.Add(1)
}

// Load is the current value (nil before the first Publish).
func (m *Mirror[T]) Load() *T { return m.p.Load() }

// Version counts publications, so a reader can tell whether anything changed since it last looked.
func (m *Mirror[T]) Version() uint64 { return m.ver.Load() }

// WorldState is the frozen state of one world that main attaches to each of its lines and
// publishes on change (24 section 2.1, step 1): what a context reads instead of asking main. GMCP
// holds the client's frozen GMCP tree (shared structurally; never modified once published).
type WorldState struct {
	World     string
	Seq       uint64 // the line it was frozen for (0: a publication between lines)
	Connected bool
	Prompt    string
	GMCP      any
	LastInput time.Time // the user's last input to the world (TF's idle)
	LastRecv  time.Time // the last data from the game (TF's sidle)
	At        time.Time // when it was frozen
}

// WorldMirrors are main's published WorldState per world. Safe for concurrent use.
type WorldMirrors struct {
	m atomic.Pointer[map[string]*Mirror[WorldState]]
}

// Mirror is world's mirror, created on first use. Call it on main (the writer); readers use Load.
func (w *WorldMirrors) Mirror(world string) *Mirror[WorldState] {
	cur := w.m.Load()
	if cur != nil {
		if m, ok := (*cur)[world]; ok {
			return m
		}
	}
	next := make(map[string]*Mirror[WorldState], 1)
	if cur != nil {
		for k, v := range *cur {
			next[k] = v
		}
	}
	m := &Mirror[WorldState]{}
	next[world] = m
	w.m.Store(&next)
	return m
}

// Load is world's latest state (nil when none was published).
func (w *WorldMirrors) Load(world string) *WorldState {
	cur := w.m.Load()
	if cur == nil {
		return nil
	}
	if m, ok := (*cur)[world]; ok {
		return m.Load()
	}
	return nil
}

// Forget drops world's mirror (the world was closed).
func (w *WorldMirrors) Forget(world string) {
	cur := w.m.Load()
	if cur == nil {
		return
	}
	if _, ok := (*cur)[world]; !ok {
		return
	}
	next := make(map[string]*Mirror[WorldState], len(*cur))
	for k, v := range *cur {
		if k != world {
			next[k] = v
		}
	}
	w.m.Store(&next)
}

// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"fmt"
	"sync"

	"github.com/waypointmu/waypointmu/core"
)

// ---- script limits (Preferences > Advanced > Script limits) ----

type limitsState struct {
	mu     sync.RWMutex
	global core.ScriptLimits
	worlds map[string]core.ScriptLimits // by saved world id
}

// SetScriptLimits sets the global limits and the per-world overrides (keyed by saved world id; a
// zero field inherits). Running runtimes read them at their next call.
func (e *Engine) SetScriptLimits(global core.ScriptLimits, worlds map[string]core.ScriptLimits) error {
	if err := global.WithDefaults().Validate(); err != nil {
		return err
	}
	for id, w := range worlds {
		if err := global.WithDefaults().Merge(w).Validate(); err != nil {
			return fmt.Errorf("world %s: %w", id, err)
		}
	}
	e.lim.mu.Lock()
	e.lim.global = global
	e.lim.worlds = worlds
	e.lim.mu.Unlock()
	return nil
}

// limits are a world's script limits: the defaults, the global settings, the world's override.
// On the loop (lang/lua and lang/js call it).
func (e *Engine) limits(world string) core.ScriptLimits {
	e.lim.mu.RLock()
	defer e.lim.mu.RUnlock()
	l := e.lim.global.WithDefaults()
	if s := e.sessions[world]; s != nil && s.worldID != "" {
		if o, ok := e.lim.worlds[s.worldID]; ok {
			l = l.Merge(o)
		}
	}
	return l
}

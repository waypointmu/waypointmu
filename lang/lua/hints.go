// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// hints.go: wpmu.hints (docs/design/19-window-management.md §8.5) and wpmu.ui.panels() for the
// user's Lua scripts. Their hints are the "user" owner's (category user, priority at most 60).

import (
	"sync"

	"github.com/waypointmu/waypointmu/abi"
)

// HintsFunc is the client's hints service: op show (with h), clear (h.ID; "" = all of owner's),
// on (whether owner's category is on).
type HintsFunc = abi.HintsFunc

// PanelsFunc lists a world's panels as the primary head shows them, as []any of map[string]any
// (the fields of wm.PanelInfo).
type PanelsFunc func(world string) (any, error)

var hintFns, panelFns sync.Map // *Runtime -> HintsFunc / PanelsFunc

// SetHints gives the runtime's scripts wpmu.hints. nil removes it.
func (r *Runtime) SetHints(fn HintsFunc) {
	if fn == nil {
		hintFns.Delete(r)
		return
	}
	hintFns.Store(r, fn)
}

// SetPanels gives the runtime's scripts wpmu.ui.panels(). nil removes it.
func (r *Runtime) SetPanels(fn PanelsFunc) {
	if fn == nil {
		panelFns.Delete(r)
		return
	}
	panelFns.Store(r, fn)
}

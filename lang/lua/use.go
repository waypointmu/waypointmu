// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sync"
)

// UseFunc switches a widget or an available package on for a world. player says the calling code
// is the player's own script, not a package's.
type UseFunc func(world, owner string, player bool, id string) error

var useFns sync.Map // *Runtime -> UseFunc

// SetUse gives the runtime's scripts wpmu.use(id). nil removes it.
func (r *Runtime) SetUse(fn UseFunc) {
	if fn == nil {
		useFns.Delete(r)
		return
	}
	useFns.Store(r, fn)
}

// UnloadFile removes a script loaded with LoadFile: what it made goes, and Reload no longer
// re-runs it.
func (r *Runtime) UnloadFile(name string) {
	if r.closed {
		return
	}
	kept := r.units[:0]
	for _, u := range r.units {
		if u.kind != "file" || u.name != name {
			kept = append(kept, u)
		}
	}
	r.units = kept
	r.Unload(name)
}

// HasFile reports whether name is a script loaded with LoadFile.
func (r *Runtime) HasFile(name string) bool {
	if r.closed {
		return false
	}
	for _, u := range r.units {
		if u.kind == "file" && u.name == name {
			return true
		}
	}
	return false
}

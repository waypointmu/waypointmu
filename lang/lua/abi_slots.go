// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"time"

	"github.com/waypointmu/waypointmu/abi/slotspec"
)

// wpmu.ui.slot, wpmu.ui.bar and wpmu.ui.target are table entries (abi/slots.go); the entries of
// every script, Lua and JavaScript, live in one slotspec.Registry the front end reads.

// SlotEntry is one script's entry in a slot, as a front end draws it.
type SlotEntry = slotspec.Entry

// slotRegistry is the registry this runtime's scripts put entries in (Options.Slots, else its own).
func (r *Runtime) slotRegistry() *slotspec.Registry {
	if r.slots == nil {
		if r.opts.Slots != nil {
			r.slots = r.opts.Slots
		} else {
			r.slots = slotspec.NewRegistry(func(w string) {
				if f := r.opts.OnSlots; f != nil {
					f(w)
				}
			}, func(d time.Duration, fn func()) { r.host.Schedule(d, fn) }, r.clock.Now)
		}
	}
	return r.slots
}

// Slots lists the entries shown in the slots of world, by slot, order, package, id.
func (r *Runtime) Slots(world string) []SlotEntry { return r.slotRegistry().Slots(world) }

// RunSlot runs the callback of a button the player clicked (slotspec.Registry.Run): item is a
// button's id or a layout button's id (then the entry's onEvent gets {id, event = "click"}). Only a
// front end calls it, on the loop, in the scope of a typed line.
func (r *Runtime) RunSlot(world, pkg, slot, entry, item string) error {
	if r.closed {
		return ErrClosed
	}
	return r.slotRegistry().Run(world, pkg, slot, entry, item)
}

// dropSlots removes the entries of owner ("" every script's of this runtime): they go with the script.
func (r *Runtime) dropSlots(owner string) {
	if r.slots == nil {
		return
	}
	r.slots.Drop(func(e *slotspec.Rec) bool { return e.Scope == any(r) && (owner == "" || e.Owner == "lua:"+owner) })
}

// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import "sync"

// PointerReport is the pointer as a head last reported it (wpmu.ui.pointer reads it).
//
// The contract for a head: call SetPointer with the head's id, the pointer's position in cells
// (fractions allowed: a GUI passes its pixels divided by its cell size, as HitTest takes them),
// and whether the pointer is over the head's surface. Call it on every move, and again with
// inside false when the pointer leaves the surface. Position is not a permission: any script
// that has a window may read it.
type PointerReport struct {
	Head   string  // the head the pointer is on
	X, Y   float64 // cells on that head
	Inside bool    // over the head's surface
}

var pointer struct {
	sync.Mutex
	last *PointerReport
}

// SetPointer records where a head's pointer is (the seam heads report through).
func SetPointer(head string, x, y float64, inside bool) {
	pointer.Lock()
	defer pointer.Unlock()
	pointer.last = &PointerReport{Head: head, X: x, Y: y, Inside: inside}
}

// Pointer is the last report, or nil when no head has reported a pointer yet. The result is a
// copy, so the caller may keep it.
func Pointer() *PointerReport {
	pointer.Lock()
	defer pointer.Unlock()
	if pointer.last == nil {
		return nil
	}
	p := *pointer.last
	return &p
}

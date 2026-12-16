// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import "testing"

// A head reports the pointer; the engine keeps the last report, as a copy.
func TestPointerKeepsTheLastReport(t *testing.T) {
	pointer.Lock()
	pointer.last = nil
	pointer.Unlock()
	if Pointer() != nil {
		t.Fatal("a pointer before any head reported one")
	}
	SetPointer("gui", 3.5, 7, true)
	SetPointer("gui", 12.25, 4, false)
	p := Pointer()
	if p == nil || p.Head != "gui" || p.X != 12.25 || p.Y != 4 || p.Inside {
		t.Fatalf("last report: %+v", p)
	}
	p.X = 99
	if Pointer().X != 12.25 {
		t.Fatal("the caller changed the engine's record")
	}
}

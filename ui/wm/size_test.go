// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// wpmu.ui.windowSize and mainSize: the size in cells of a window on the size head, for an owner
// who may see it; none when there is no such window, no head, or no place.
func TestWindowSizeOnTheSizeHead(t *testing.T) {
	pointer.Lock()
	pointer.last = nil
	pointer.Unlock()
	m, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.MainSize(ui.Owner("pkg:a")); ok {
		t.Fatal("a size with no head attached")
	}
	m.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 100, H: 30})
	m.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 160, H: 50})
	if h := m.SizeHead(); h != "gui" {
		t.Fatalf("no pointer: the smallest id, got %q", h)
	}
	SetPointer("tui", 3, 3, true)
	if h := m.SizeHead(); h != "tui" {
		t.Fatalf("the pointer's head: got %q", h)
	}
	s, ok := m.MainSize(ui.Owner("pkg:a"))
	if !ok || s.W != 100 || s.H < 1 {
		t.Fatalf("main size on tui: %+v %v", s, ok)
	}
	if _, ok := m.WindowSize(ui.Owner("pkg:a"), "nope"); ok {
		t.Fatal("a size for a window that does not exist")
	}
	SetPointer("tui", 0, 0, false)
	pointer.Lock()
	pointer.last = nil
	pointer.Unlock()
}

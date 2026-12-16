// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"math"
	"sort"

	"github.com/waypointmu/waypointmu/ui"
)

// Window sizes for scripts (wpmu.ui.windowSize and mainSize). A size is the window's box on one
// head, in whole cells, and is read on the head SizeHead picks.

// CellSize is a window's size in cells.
type CellSize struct {
	W, H int
}

// SizeHead is the head a window size is read on: the head the pointer was last reported on when
// that head is attached, else the attached head with the smallest id. "" when no head is attached.
func (w *WM) SizeHead() string {
	if p := Pointer(); p != nil {
		if _, ok := w.heads[p.Head]; ok {
			return p.Head
		}
	}
	ids := make([]string, 0, len(w.heads))
	for id := range w.heads {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return ""
	}
	sort.Strings(ids)
	return ids[0]
}

// WindowSize is the size of the window id on the size head, for an owner who may see that window
// (its own, the console, or any with the ui:all grant). ok is false when the window does not exist,
// the owner may not see it, or it has no place on the head. A hidden window keeps its size.
func (w *WM) WindowSize(owner ui.Owner, id string) (CellSize, bool) {
	head := w.SizeHead()
	if head == "" {
		return CellSize{}, false
	}
	if _, err := w.Window(owner, id); err != nil {
		return CellSize{}, false
	}
	a, err := w.Arrange(head)
	if err != nil {
		return CellSize{}, false
	}
	for _, p := range a.Windows {
		if p.Window == id {
			return CellSize{W: int(math.Round(p.Box.W)), H: int(math.Round(p.Box.H))}, true
		}
	}
	return CellSize{}, false
}

// MainSize is the size of the main window, which is the console (ConsoleID).
func (w *WM) MainSize(owner ui.Owner) (CellSize, bool) { return w.WindowSize(owner, ConsoleID) }

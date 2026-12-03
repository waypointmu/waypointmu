// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import "github.com/itsnotyoutoday/waypointmu/ui"

// ApplyVariants returns a copy of root with each node's "variants" prop resolved for the head, as
// Views does. Heads that follow the model stream (front/tui) use it on their own snapshot.
func ApplyVariants(h HeadInfo, root *ui.Node) *ui.Node { return applyVariants(&h, root) }

// WindowTree returns the ui tree a window shows.
func (w *WM) WindowTree(id string) (string, bool) {
	win, ok := w.windows[id]
	if !ok {
		return "", false
	}
	return win.Tree, true
}

// FrameTree returns the frame tree of a screen ("" when it has none).
func (w *WM) FrameTree(screen string) string {
	if s := w.screens[screen]; s != nil {
		return s.Frame
	}
	return ""
}

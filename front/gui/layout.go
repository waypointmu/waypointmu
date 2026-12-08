// SPDX-License-Identifier: GPL-3.0-or-later

package gui

import (
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// Layout is the window-manager part of the model stream for the GUI head: where each window goes,
// which tree it shows, the screen's frame and the theme. Together with the ui.Snapshot and
// ui.Updates of those trees it is everything the React front end draws (docs/design/13-ui-api.md).
// It is front/tui's Layout in the GUI's own package (front ends never import each other).
type Layout struct {
	Session   string              `json:"session"` // the world whose window manager this is
	Head      wm.HeadInfo         `json:"head"`
	Arrange   wm.Arrangement      `json:"arrange"`
	Trees     map[string]string   `json:"trees"`  // window id -> ui tree id
	Titles    map[string]string   `json:"titles"` // window id -> title
	Owners    map[string]ui.Owner `json:"owners"`
	FrameTree string              `json:"frameTree,omitempty"`
	Theme     wm.Theme            `json:"theme"`
	State     string              `json:"state"` // theme state: "normal", "red", "yellow"
}

// LayoutFromWM builds the Layout message for one head of session's window manager. Call it on the
// loop that owns w.
func LayoutFromWM(w *wm.WM, session, headID string) (Layout, error) {
	a, err := w.Arrange(headID)
	if err != nil {
		return Layout{}, err
	}
	l := Layout{Session: session, Arrange: a, Trees: map[string]string{}, Titles: map[string]string{},
		Owners: map[string]ui.Owner{}, FrameTree: w.FrameTree(a.Screen), State: w.State()}
	for _, h := range w.Heads() {
		if h.ID == headID {
			l.Head = h
			l.Head.Supports = nil // a function: not part of the wire form
		}
	}
	for _, p := range a.Windows {
		if t, ok := w.WindowTree(p.Window); ok {
			l.Trees[p.Window] = t
			l.Titles[p.Window] = p.Spec.Title
		}
		// a front end matches a hosted surface to the screen of the package that drew it
		if win, err := w.Window(ui.Owner("engine"), p.Window); err == nil && win.Hosted() {
			l.Owners[p.Window] = win.Owner
		}
	}
	t := w.Theme()
	l.Theme = *t.Extend(t.Name, wm.Theme{})
	return l, nil
}

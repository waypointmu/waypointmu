// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"fmt"
	"github.com/waypointmu/waypointmu/ui/mud3d"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// Scene is everything one terminal frame is drawn from: an immutable copy, so the renderer never
// reads loop-owned state (docs/design/02-concurrency.md, rule 3).
type Scene struct {
	Head    wm.HeadInfo
	Arrange wm.Arrangement
	Views   []wm.View // drawing order: layer, then z
	Frame   *ui.Node  // the screen's frame tree, nil for none
	Theme   wm.Theme
	State   string // theme state: "normal", "red", "yellow"
	// NoArt: the terminal does not show UTF-8, or has fewer than 256 colours, so compiled art's
	// character grids are not used and a canvas draws its fallback widgets.
	NoArt bool
	// Pointed: the pointer is at the cell PointerX, PointerY, and the control there is lit.
	Pointed            bool
	PointerX, PointerY int
	// Map is the display's tier for mapview widgets (MapTierFor). Nil: truecolour, or 16 colours
	// when NoArt is set.
	Map *MapTier
	// Pictures gives the engine's picture (PNG bytes) for a mud3d node's picture name, or an error. Nil: none.
	Pictures func(name string) ([]byte, error)
}

// SceneFromWM builds a Scene for one head. Call it on the loop that owns w.
func SceneFromWM(w *wm.WM, headID string) (Scene, error) {
	a, views, frame, err := w.Views(headID)
	if err != nil {
		return Scene{}, err
	}
	var head wm.HeadInfo
	for _, h := range w.Heads() {
		if h.ID == headID {
			head = h
		}
	}
	t := w.Theme()
	return Scene{Head: head, Arrange: a, Views: views, Frame: frame, Theme: *t.Extend(t.Name, wm.Theme{}), State: w.State(),
		Pictures: mud3d.Shared.Request}, nil
}

// Layout is the window-manager part of the model stream for one head: where each window goes and
// which tree it shows. Together with the ui.Snapshot and ui.Updates of those trees it is enough to
// draw the head (Head.Deliver).
type Layout struct {
	Head      wm.HeadInfo       `json:"head"`
	Arrange   wm.Arrangement    `json:"arrange"`
	Trees     map[string]string `json:"trees"`  // window id -> ui tree id
	Titles    map[string]string `json:"titles"` // window id -> title
	Owners    map[string]ui.Owner
	FrameTree string   `json:"frameTree,omitempty"`
	Theme     wm.Theme `json:"theme"`
	State     string   `json:"state"`
}

// LayoutFromWM builds the Layout message for one head. Call it on the loop that owns w.
func LayoutFromWM(w *wm.WM, headID string) (Layout, error) {
	a, err := w.Arrange(headID)
	if err != nil {
		return Layout{}, err
	}
	l := Layout{Arrange: a, Trees: map[string]string{}, Titles: map[string]string{}, Owners: map[string]ui.Owner{},
		FrameTree: w.FrameTree(a.Screen), State: w.State()}
	for _, h := range w.Heads() {
		if h.ID == headID {
			l.Head = h
			l.Head.Supports = nil
		}
	}
	for _, p := range a.Windows {
		if t, ok := w.WindowTree(p.Window); ok {
			l.Trees[p.Window] = t
			l.Titles[p.Window] = p.Spec.Title
		}
	}
	t := w.Theme()
	l.Theme = *t.Extend(t.Name, wm.Theme{})
	return l, nil
}

// BuildScene turns a snapshot of trees and a Layout into a Scene, applying the head's variants.
// supports answers display.Supports for variants (nil: none).
func BuildScene(snap ui.Snapshot, l Layout, supports func(string) bool) (Scene, error) {
	head := l.Head
	head.Supports = supports
	sc := Scene{Head: head, Arrange: l.Arrange, Theme: l.Theme, State: l.State}
	for _, p := range l.Arrange.Windows {
		if p.Hidden {
			continue
		}
		id, ok := l.Trees[p.Window]
		if !ok {
			continue
		}
		tr, ok := snap.Tree(id)
		if !ok || tr.Root == nil {
			continue
		}
		sc.Views = append(sc.Views, wm.View{Placement: p, Title: l.Titles[p.Window], Owner: l.Owners[p.Window], Root: wm.ApplyVariants(head, tr.Root)})
	}
	if l.FrameTree != "" {
		tr, ok := snap.Tree(l.FrameTree)
		if !ok {
			return sc, fmt.Errorf("tui: frame tree %q not in the snapshot", l.FrameTree)
		}
		sc.Frame = wm.ApplyVariants(head, tr.Root)
	}
	return sc, nil
}

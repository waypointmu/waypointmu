// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.arrangement: a world's current arrangement of panels and widgets (snap regions,
// placement, sizes, tabs, folds), as the client keeps it for its front (ui/wm/arrangement.go).
//
//	wpmu.ui.arrangement.get(opts?)     the arrangement, a JSON-able object ({} when never arranged)
//	wpmu.ui.arrangement.set(a, opts?)  replace it: open windows and widgets move at once
//	wpmu.ui.arrangement.legacy(opts?)  {name: {front: arrangement}} left in the world's file by
//	                                   builds before API 41, read-only, for a one-time import;
//	                                   official client-level extensions only
//
// opts is {world?: string}. Who may: ui:arrangement. A world package acts on its own world only
// (naming another is refused); an official client-level extension (global) must name the world and
// also needs ui:worlds. A change raises the event arrangement.changed {world}, in the world's
// session and, for client-level extensions, once more in the client's (session "").

import (
	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// The entries are in abi/wmui.go; these helpers are the slot and target code's.

var _ = abi.ErrPermission

// arrangementWM is the window manager of world and its head (nil: the world has none yet).
func (r *Realm) arrangementWM(world string) (*wm.WM, string) {
	if r.rt.rs.o.WM == nil || (world != r.rt.world && r.rt.rs.o.WorldOpen != nil && !r.rt.rs.o.WorldOpen(world)) {
		return nil, ""
	}
	m := r.rt.rs.o.WM(world)
	if m == nil {
		return nil, ""
	}
	head := ""
	if hs := m.Heads(); len(hs) > 0 {
		head = hs[0].ID
	}
	return m, head
}

func (r *Realm) arrangementFront() string {
	if f := r.rt.rs.o.Front; f != "" {
		return f
	}
	return "gui"
}

// ArrangementChanged tells a world's packages and the client-level extensions that the world's
// arrangement is another now. A host calls it for the player's own moves, on the loop.
func (rs *Runtimes) ArrangementChanged(world string) {
	ev := map[string]any{"world": world}
	sess := world
	if rs.o.Session != nil {
		sess = rs.o.Session(world)
	}
	rs.bus.Raise(sess, "arrangement.changed", ev)
	rs.bus.Raise("", "arrangement.changed", ev)
}

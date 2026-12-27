// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// summary.go: what a world's GMCP+ presentation shows now, in the few words scripts need
// (wpmu.world.gplus): whether GMCP+ is in use, the look in force, and the views presented.

import (
	"slices"
	"sort"
)

// ViewRef is one view presented now.
type ViewRef struct {
	// ID is the view's name in its package.
	ID string `json:"id"`
	// Role is what the view is for, one of Roles. GMCP+ views carry no role attribute yet, so it
	// is the view's name when that name is itself a role word, else "other".
	Role string `json:"role"`
}

// Roles are the roles a view may have.
var Roles = []string{"vitals", "room", "map", "inventory", "chat", "group", "status", "other"}

// Summary is a world's GMCP+ state as scripts see it.
type Summary struct {
	Active bool      `json:"active"`
	// Layout is the assigned look's id while the game's own screen shows; null otherwise. In the
	// widgets and text views the game lays nothing out, so the player's widgets have their place.
	Layout *string   `json:"layout"`
	Views  []ViewRef `json:"views"`
}

func roleOf(view string) string {
	if slices.Contains(Roles, view) {
		return view
	}
	return "other"
}

// Summary describes the world's presentation now. A text-only presentation has no views.
func (w *World) Summary() Summary {
	s := Summary{Views: []ViewRef{}}
	pr := w.presentation()
	if p := w.look(); pr.is == Immersive && p != nil && p.set.GMCP.Look != nil {
		id := p.set.GMCP.Look.ID
		s.Layout = &id
	}
	if pr.is == TextOnly {
		return s
	}
	seen := map[string]bool{}
	for _, r := range pr.regions {
		if _, ok := r.pkg.view(r.view); ok && !seen[r.view] {
			seen[r.view] = true
			s.Views = append(s.Views, ViewRef{ID: r.view, Role: roleOf(r.view)})
		}
	}
	sort.Slice(s.Views, func(i, j int) bool { return s.Views[i].ID < s.Views[j].ID })
	return s
}

// Summary describes a session's GMCP+ presentation; Active says the game answered the GMCP+
// hello on this connection. A session that is not attached has the zero summary.
func (c *Client) Summary(session string) Summary {
	w, ok := c.World(session)
	if !ok {
		return Summary{Views: []ViewRef{}}
	}
	s := w.Summary()
	_, s.Active = c.o.GNext.Welcome(session)
	return s
}

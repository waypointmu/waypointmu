// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_wm.go: the window-management additions of docs/design/19-window-management.md §7.4 and the
// hints service of §8.5: wpmu.hints.show/clear/on, wpmu.ui.panels(), and per-window attention and
// requestShow. The wpmu-ui library wraps the ui._raw ones as Window methods.

import (
	"encoding/json"
	"errors"

	"github.com/itsnotyoutoday/waypointmu/hints"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// HintsFunc is the client's hints service for one world: op show (with h), clear (h.ID, "" for
// all of owner's), on (whether owner's category is on).
type HintsFunc func(world, owner, op string, h hints.Hint) (any, error)

var wmAPI = []APIEntry{
	{"hints.show", Sync, []string{"hint"}},
	{"hints.clear", Sync, []string{"id"}},
	{"hints.on", Sync, nil},
	{"ui.panels", Sync, nil},
	{"ui._raw.wm.attention", Sync, []string{"id", "level"}},
	{"ui._raw.wm.requestShow", Sync, []string{"id"}},
}

// hintsOwner is a realm's owner as the hints service names it: "user" for the user's scripts,
// "ext:<id>" for an extension, "pkg:<id>" for a game's package.
func (r *Realm) hintsOwner() string {
	switch r.owner.Kind {
	case perm.User:
		return "user"
	case perm.Extension:
		return "ext:" + r.id
	}
	return "pkg:" + r.id
}

func init() {
	API = append(API, wmAPI...)
	fns := map[string]syncFn{
		"hints.show": func(r *Realm, a args) (any, error) {
			f := r.rt.rs.o.Hints
			if f == nil {
				return nil, errors.New("hints are not available in this client")
			}
			var in struct {
				ID       string `json:"id"`
				Text     string `json:"text"`
				Short    string `json:"short"`
				Context  string `json:"context"`
				Panel    string `json:"panel"`
				Priority int    `json:"priority"`
				Once     bool   `json:"once"`
				Category string `json:"category"`
			}
			if len(a) < 1 || json.Unmarshal(a[0], &in) != nil {
				return nil, errors.New("hints.show: give {id, text, context?, panel?, priority?, once?, short?}")
			}
			owner := r.hintsOwner()
			h := hints.Hint{ID: in.ID, Text: in.Text, Short: in.Short, Context: in.Context, Priority: in.Priority,
				Owner: owner, Category: in.Category}
			if in.Context == "panel" || in.Panel != "" {
				// a panel of the caller's own: its id becomes the panel's key
				h.Context = "panel:" + wm.PanelKeyFor(r.uiOwner(), in.Panel)
				if owner == "user" {
					h.Context = "panel:" + wm.PanelKeyFor("user", in.Panel)
				}
			}
			if in.Once {
				h.Kind = hints.Once
			}
			return f(r.rt.world, owner, "show", h)
		},
		"hints.clear": func(r *Realm, a args) (any, error) {
			f := r.rt.rs.o.Hints
			if f == nil {
				return nil, nil
			}
			return f(r.rt.world, r.hintsOwner(), "clear", hints.Hint{ID: a.str(0)})
		},
		"hints.on": func(r *Realm, _ args) (any, error) {
			f := r.rt.rs.o.Hints
			if f == nil {
				return false, nil
			}
			return f(r.rt.world, r.hintsOwner(), "on", hints.Hint{})
		},
		"ui.panels": func(r *Realm, _ args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			head := ""
			if hs := m.Heads(); len(hs) > 0 {
				head = hs[0].ID
			}
			owner := r.uiOwner()
			if r.owner.Kind == perm.User {
				owner = "engine" // the user's scripts see every panel of their world
			}
			return m.Panels(owner, head), nil
		},
		"ui._raw.wm.attention": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			if a.str(1) == "clear" {
				return nil, m.ClearAttention(r.uiOwner(), a.str(0))
			}
			return nil, m.Attend(r.uiOwner(), a.str(0), a.str(1), "")
		},
		"ui._raw.wm.requestShow": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			return nil, m.RequestShow(r.uiOwner(), a.str(0))
		},
	}
	for k, f := range fns {
		syncFns[k] = f
	}
}

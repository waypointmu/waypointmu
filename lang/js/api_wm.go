// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_wm.go: the window-management additions of docs/design/19-window-management.md §7.4 and the
// hints service of §8.5: wpmu.hints.show/clear/on, wpmu.ui.panels(), and per-window attention and
// requestShow. Cairn wraps the ui._raw ones as Window methods.

import (
	"github.com/waypointmu/waypointmu/abi"

	"github.com/waypointmu/waypointmu/perm"
)

// HintsFunc is the client's hints service for one world: op show (with h), clear (h.ID, "" for
// all of owner's), on (whether owner's category is on).
type HintsFunc = abi.HintsFunc

var wmAPI = []APIEntry{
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
	}
	for k, f := range fns {
		syncFns[k] = f
	}
}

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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

var arrangementAPI = []APIEntry{
	{"ui.arrangement.get", Sync, []string{"opts"}},
	{"ui.arrangement.set", Sync, []string{"a", "opts"}},
	{"ui.arrangement.legacy", Sync, []string{"opts"}},
}

// arrangementTarget resolves the world a call is for and checks the permissions.
func (r *Realm) arrangementTarget(a args, optsAt int) (string, error) {
	if err := r.check(perm.UIArrangement); err != nil {
		return "", err
	}
	if r.rt.rs.o.ArrangementPath == nil {
		return "", errors.New("arrangements are not available in this client")
	}
	var o struct {
		World string `json:"world"`
	}
	if len(a) > optsAt && len(a[optsAt]) > 0 && string(a[optsAt]) != "null" {
		if err := json.Unmarshal(a[optsAt], &o); err != nil {
			return "", errors.New("arrangement: options {world?} expected")
		}
	}
	world := r.rt.world
	if o.World != "" && o.World != world {
		if !r.clientLevel() {
			return "", fmt.Errorf("%w: a world package acts on its own world only", errPermission)
		}
		if err := r.check(perm.UIWorlds); err != nil {
			return "", err
		}
		world = o.World
	} else if r.clientLevel() {
		return "", errors.New("arrangement: a client-level extension names the world: {world}")
	}
	if world == "" || len(world) > maxWorldName || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New("arrangement: a world name expected")
	}
	if pm := r.rt.rs.o.Perm; pm != nil && world != r.rt.world && pm.ScriptsOff(world) {
		return "", fmt.Errorf("%w: scripts are off in %s", errPermission, world)
	}
	return world, nil
}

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

func init() {
	API = append(API, arrangementAPI...)
	syncFns["ui.arrangement.get"] = func(r *Realm, a args) (any, error) {
		w, err := r.arrangementTarget(a, 0)
		if err != nil {
			return nil, err
		}
		m, head := r.arrangementWM(w)
		return wm.ReadArrangement(m, r.rt.rs.o.ArrangementPath(w), head, r.arrangementFront())
	}
	syncFns["ui.arrangement.set"] = func(r *Realm, a args) (any, error) {
		w, err := r.arrangementTarget(a, 1)
		if err != nil {
			return nil, err
		}
		if len(a) < 1 {
			return nil, errors.New("arrangement: an arrangement expected")
		}
		m, head := r.arrangementWM(w)
		if err := wm.SetArrangement(m, r.rt.rs.o.ArrangementPath(w), w, head, r.arrangementFront(), a[0], r.rt.rs.o.Loop.Clock().Now()); err != nil {
			return nil, err
		}
		r.rt.rs.ArrangementChanged(w)
		return nil, nil
	}
	syncFns["ui.arrangement.legacy"] = func(r *Realm, a args) (any, error) {
		if !r.clientLevel() || !r.owner.Official {
			return nil, fmt.Errorf("%w: only the client's own extensions import old files", errPermission)
		}
		w, err := r.arrangementTarget(a, 0)
		if err != nil {
			return nil, err
		}
		f, err := wm.ReadLayouts(r.rt.rs.o.ArrangementPath(w))
		if err != nil {
			return nil, err
		}
		delete(f.Profiles, wm.DefaultProfile)
		return f.Profiles, nil
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.layouts (design 19 7.4 calls it wpmu.ui.layout; cairn installs its own XML layout loader
// under that name, so the saved layouts live one letter over): the named window layouts of a world (docs/design/19-window-management.md 7.4).
// A layout is the whole placement of the world's panels as the window manager keeps it (dock slots,
// tabs, floating boxes, minimised and hidden panels), stored as a named profile in the world's
// panel-layouts file next to the automatic one (ui/wm/layoutnames.go).
//
//	wpmu.ui.layouts.save(name, opts?)     keep the current placement under a name
//	wpmu.ui.layouts.load(name, opts?)     apply it to the open windows and remember it for windows
//	                                     opened later (it becomes the world's automatic layout)
//	wpmu.ui.layouts.list(opts?)           the names, sorted
//	wpmu.ui.layouts.remove(name, opts?)
//	wpmu.ui.layouts.export(name, opts?)   the layout as a JSON-able document
//	wpmu.ui.layouts.import(doc, opts?)    validate strictly and merge a document; returns the names
//
// opts is {world?: string}. Who may: ui:layout. A world package acts on its own world only (naming
// another is refused); an official client-level extension (global) must name the world and also
// needs ui:worlds. Every change raises the event layout.changed {world, name, op}, op being save,
// load, remove or import, in the world's session and, for client-level extensions, once more
// in the client's (session "").

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

var layoutAPI = []APIEntry{
	{"ui.layouts.save", Sync, []string{"name", "opts"}},
	{"ui.layouts.load", Sync, []string{"name", "opts"}},
	{"ui.layouts.list", Sync, []string{"opts"}},
	{"ui.layouts.remove", Sync, []string{"name", "opts"}},
	{"ui.layouts.export", Sync, []string{"name", "opts"}},
	{"ui.layouts.import", Sync, []string{"doc", "opts"}},
}

// layoutTarget resolves the world a layout call is for and checks the permissions.
func (r *Realm) layoutTarget(a args, optsAt int) (string, error) {
	if err := r.check(perm.UILayout); err != nil {
		return "", err
	}
	if r.rt.rs.o.LayoutsPath == nil {
		return "", errors.New("layouts are not available in this client")
	}
	var o struct {
		World string `json:"world"`
	}
	if len(a) > optsAt && len(a[optsAt]) > 0 && string(a[optsAt]) != "null" {
		if err := json.Unmarshal(a[optsAt], &o); err != nil {
			return "", errors.New("layout: options {world?} expected")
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
		return "", errors.New("layout: a client-level extension names the world: {world}")
	}
	if world == "" || len(world) > maxWorldName || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New("layout: a world name expected")
	}
	if pm := r.rt.rs.o.Perm; pm != nil && world != r.rt.world && pm.ScriptsOff(world) {
		return "", fmt.Errorf("%w: scripts are off in %s", errPermission, world)
	}
	return world, nil
}

// layoutWM is the window manager of world and its head (nil: the world has none yet).
func (r *Realm) layoutWM(world string) (*wm.WM, string) {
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

func (r *Realm) layoutFront() string {
	if f := r.rt.rs.o.Front; f != "" {
		return f
	}
	return "gui"
}

// layoutChanged tells the world's packages and the client-level extensions.
func (r *Realm) layoutChanged(world, name, op string) {
	ev := map[string]any{"world": world, "name": name, "op": op}
	rs := r.rt.rs
	sess := world
	if rs.o.Session != nil {
		sess = rs.o.Session(world)
	}
	rs.bus.Raise(sess, "layout.changed", ev)
	rs.bus.Raise("", "layout.changed", ev)
}

func init() {
	API = append(API, layoutAPI...)
	nameOf := func(a args) (string, error) {
		n := a.str(0)
		return n, wm.CheckLayoutName(n)
	}
	syncFns["ui.layouts.save"] = func(r *Realm, a args) (any, error) {
		name, err := nameOf(a)
		if err != nil {
			return nil, err
		}
		w, err := r.layoutTarget(a, 1)
		if err != nil {
			return nil, err
		}
		m, head := r.layoutWM(w)
		if err := wm.SaveNamedLayout(m, r.rt.rs.o.LayoutsPath(w), w, name, head, r.layoutFront(), r.rt.rs.o.Loop.Clock().Now()); err != nil {
			return nil, err
		}
		r.layoutChanged(w, name, "save")
		return nil, nil
	}
	syncFns["ui.layouts.load"] = func(r *Realm, a args) (any, error) {
		name, err := nameOf(a)
		if err != nil {
			return nil, err
		}
		w, err := r.layoutTarget(a, 1)
		if err != nil {
			return nil, err
		}
		m, head := r.layoutWM(w)
		if err := wm.LoadNamedLayout(m, r.rt.rs.o.LayoutsPath(w), w, name, head, r.layoutFront(), r.rt.rs.o.Loop.Clock().Now()); err != nil {
			return nil, err
		}
		r.layoutChanged(w, name, "load")
		return nil, nil
	}
	syncFns["ui.layouts.list"] = func(r *Realm, a args) (any, error) {
		w, err := r.layoutTarget(a, 0)
		if err != nil {
			return nil, err
		}
		return append([]string{}, wm.LayoutNames(r.rt.rs.o.LayoutsPath(w))...), nil
	}
	syncFns["ui.layouts.remove"] = func(r *Realm, a args) (any, error) {
		name, err := nameOf(a)
		if err != nil {
			return nil, err
		}
		w, err := r.layoutTarget(a, 1)
		if err != nil {
			return nil, err
		}
		if err := wm.DeleteProfile(r.rt.rs.o.LayoutsPath(w), w, name); err != nil {
			return nil, err
		}
		r.layoutChanged(w, name, "remove")
		return nil, nil
	}
	syncFns["ui.layouts.export"] = func(r *Realm, a args) (any, error) {
		name, err := nameOf(a)
		if err != nil {
			return nil, err
		}
		w, err := r.layoutTarget(a, 1)
		if err != nil {
			return nil, err
		}
		b, err := wm.ExportLayouts(r.rt.rs.o.LayoutsPath(w), name)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(b), nil
	}
	syncFns["ui.layouts.import"] = func(r *Realm, a args) (any, error) {
		w, err := r.layoutTarget(a, 1)
		if err != nil {
			return nil, err
		}
		if len(a) < 1 {
			return nil, errors.New("layout: a document expected")
		}
		raw := []byte(a[0])
		var s string
		if json.Unmarshal(raw, &s) == nil { // the text of an export is accepted too
			raw = []byte(s)
		}
		names, err := wm.ImportLayoutData(r.rt.rs.o.LayoutsPath(w), w, raw)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			r.layoutChanged(w, n, "import")
		}
		return names, nil
	}
}

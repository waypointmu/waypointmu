// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/abi/slotspec"
	"github.com/waypointmu/waypointmu/gfx"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.slot, wpmu.ui.bar and wpmu.ui.target(address): one addressing model for everything a
// script puts on screen (docs/design 38, docs/design/ui-surfaces). An ITEM is attached to a TARGET:
//
//	wpmu.ui.target(addr).put(id, spec, opts?)    add or replace this package's item id
//	wpmu.ui.target(addr).remove(id, opts?)       true when it existed
//	wpmu.ui.target(addr).list(opts?)             this package's items on the target
//	wpmu.ui.target(addr).need(mode?)             the permission string the target needs
//	wpmu.ui.target(addr).request(why?)           ask the player for that permission (a promise)
//	wpmu.ui.targets()                            what this front end supports (per slot, mode, content form)
//	wpmu.ui.windows(opts?)                       the open windows: key, name, owner, title, regions
//
// Addresses (ui/wm/address.go): [scope/]shell:<slot> | window:<key>[#<region>]; scope is
// "world:<w>/" or "client/"; the text area is window:textport (aliases console, main); a window
// key is <owner>/<id> (pkg:c/waypointmu/waypoint-room/room, user/side, game/frame.side); a bare id
// is the caller's own window. wpmu.ui.slot.* and wpmu.ui.bar.* are sugar for target("shell:<slot>").
//
// spec is the slot spec (items, layout or canvas, abi/slotspec) plus, for a window or region:
// mode ("inline", "edge" or "over"; shell slots are inline), anchor, size {w, h}, opacity,
// interactive and title. Permissions decide by WHAT is targeted (perm/warn.go): a shell slot needs
// ui:slot:<slot>; own windows and those of the same namespace ui:overlay; the text area with mode
// over ui:overlay.cover; another namespace's window ui:overlay.other:<window key>[#<region>]. The
// blank ui:slot, ui:bar and ui:overlay.other cover any target of their kind. Nothing a game sends
// can create, move or remove an item: the only way in is this API, called by code the player
// installed. One registry (slotspec.Registry, Hosts.Slots) holds the entries of every script,
// JavaScript and Lua alike; a front end reads and clicks it.

func slotRegistry(c Ctx) (*slotspec.Registry, error) {
	if r := c.Hosts().Slots; r != nil {
		return r, nil
	}
	return nil, errors.New("on-screen items are not available in this client")
}

func slotFront(c Ctx) string {
	if f := c.Front(); f != "" {
		return f
	}
	return "gui"
}

// askPending is a permission that is not decided yet: the package declared it and the player is (or
// will be) asked.
func askPending(err error) bool {
	var a interface{ IsAsk() bool }
	return errors.As(err, &a) && a.IsAsk()
}

// slotAllowed checks the permission for slot: ui:slot:<slot> (the blank ui:slot covers every slot),
// and for input.above ui:bar as well.
func slotAllowed(c Ctx, slot string) error {
	err := c.Check("ui:slot:" + slot)
	if err != nil && slot == slotspec.InputAbove {
		berr := c.Check("ui:bar:" + slot)
		if berr == nil {
			return nil
		}
		if askPending(err) || askPending(berr) {
			// the question (or the refusal) is the bar's: a declared ui:bar answers it, also where the
			// package records say Deny to the slot form of the permission (the standard's packages declare ui:bar)
			return berr
		}
	}
	return err
}

func worldByNameOrID(c Ctx, s string) string {
	if f := c.Hosts().Worlds; f != nil {
		ws := f()
		for _, w := range ws {
			if w.Name == s {
				return s
			}
		}
		for _, w := range ws {
			if w.ID == s {
				return w.Name
			}
		}
	}
	return s
}

// targetWorld resolves the world a call is for from the address scope and opts {world}: a world
// package acts on its own world only; a client-level extension names the world (and needs
// ui:worlds), or uses scope "client/" for every world.
func targetWorld(c Ctx, a wm.Address, opts any) (string, error) {
	var named string
	switch o := opts.(type) {
	case nil:
	case map[string]any:
		named, _ = o["world"].(string)
	default:
		return "", errors.New("target: options {world?} expected")
	}
	if a.Scope == wm.ScopeClient {
		if !c.ClientLevel() {
			return "", WrapPermission("client/ addresses are for client-level extensions")
		}
		if err := c.Check("ui:worlds"); err != nil {
			return "", err
		}
		return slotspec.AllWorlds, nil
	}
	if a.Scope == wm.ScopeWorld {
		was := named
		named = worldByNameOrID(c, a.World)
		if was != "" && was != named {
			return "", errors.New("target: the address and the options name different worlds")
		}
	}
	world := c.World()
	if named != "" && named != world {
		if !c.ClientLevel() {
			return "", WrapPermission("a world package acts on its own world only")
		}
		if err := c.Check("ui:worlds"); err != nil {
			return "", err
		}
		world = named
	} else if c.ClientLevel() {
		return "", errors.New("target: a client-level extension names the world: world:<name>/... or {world}")
	}
	if world == "" || len(world) > MaxWorldName || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New("target: a world name expected")
	}
	if world != c.World() && c.ScriptsOff(world) {
		return "", WrapPermission("scripts are off in %s", world)
	}
	return world, nil
}

// ownsOrShares reports whether the window owner is this package or one in its namespace.
func ownsOrShares(c Ctx, owner string) bool {
	if owner == string(c.UIOwner()) {
		return true
	}
	if !strings.HasPrefix(owner, "pkg:") && !strings.HasPrefix(owner, "ext:") {
		return false // the player's own windows, Mudlet's and the game's are nobody's namespace
	}
	ns := perm.Namespace(strings.TrimPrefix(c.Owner(), "pkg:"))
	return ns != "" && wm.NamespaceOfOwner(owner) == ns
}

// targetNeeds is the permission an address needs for mode: what decides is the target.
func targetNeeds(c Ctx, a wm.Address, mode string) perm.Capability {
	if a.Kind == wm.KindShell {
		return perm.SlotCap(a.Slot)
	}
	switch {
	case a.Window == "":
		return perm.UIOverlay // the shorthand is the caller's own window
	case a.Window == wm.TextWindow:
		if mode == "over" {
			return perm.UIOverlayCover
		}
		return perm.UIOverlay
	}
	owner, _ := wm.OwnerOf(a.Window)
	if ownsOrShares(c, owner) {
		return perm.UIOverlay
	}
	return perm.OverlayOtherCap(a.Window, a.Region)
}

// targetAllowed checks the permission for a (the shell's ui:bar fallback for input.above included).
func targetAllowed(c Ctx, a wm.Address, mode string) error {
	if a.Kind == wm.KindShell {
		return slotAllowed(c, a.Slot)
	}
	need := targetNeeds(c, a, mode)
	if need == perm.UIOverlay || need == perm.UIOverlayCover {
		return c.Check(string(need))
	}
	if err := c.Check(string(need)); err != nil {
		return fmt.Errorf("%w (it puts items on the window %s of another package: ask with wpmu.ui.target(%q).request())", err, a.Window, a.String())
	}
	return nil
}

// resolveTarget parses and resolves a, checks permission and the front end: the one place an
// address is read for a call. mode is the item's mode ("" for remove and list).
func resolveTarget(c Ctx, a wm.Address, opts any, mode string, needPerm bool) (string, slotspec.Target, error) {
	world, err := targetWorld(c, a, opts)
	if err != nil {
		return "", slotspec.Target{}, err
	}
	if needPerm {
		if err := targetAllowed(c, a, mode); err != nil {
			return "", slotspec.Target{}, err
		}
	}
	front := slotFront(c)
	caps := wm.TargetsOf(front)
	if a.Kind == wm.KindShell {
		if len(wm.SlotsOf(front)) == 0 {
			return "", slotspec.Target{}, fmt.Errorf("slot: the %q slot is %w", a.Slot, caps.Shell[a.Slot].Need("it"))
		}
		for _, s := range wm.SlotsOf(front) {
			if s == a.Slot {
				return world, slotspec.Target{Slot: a.Slot}, nil
			}
		}
		return "", slotspec.Target{}, fmt.Errorf("slot.set: no slot %q here (wpmu.ui.slot.slots() lists them)", a.Slot)
	}
	if err := caps.Window.Need("items on windows"); err != nil {
		return "", slotspec.Target{}, err
	}
	if mode != "" {
		if err := caps.Modes[mode].Need("mode " + mode); err != nil {
			return "", slotspec.Target{}, err
		}
	}
	if world == slotspec.AllWorlds {
		return "", slotspec.Target{}, errors.New("target: client/ is for shell slots; name a world for a window")
	}
	m := c.WMFor(world)
	if m == nil {
		return "", slotspec.Target{}, errors.New("target: this world has no windows yet")
	}
	ra, _, err := wm.ResolveWindow(m.WindowRefs(), a, string(c.UIOwner()))
	if err != nil {
		return "", slotspec.Target{}, err
	}
	return world, slotspec.Target{Window: ra.Window, Region: ra.Region}, nil
}

// resolveTargetLoose is resolveTarget for remove and list: the permission is checked as for put,
// but a window that has closed since is not an error (its items are gone with it).
func resolveTargetLoose(c Ctx, a wm.Address, opts any) (string, slotspec.Target, error) {
	world, err := targetWorld(c, a, opts)
	if err != nil {
		return "", slotspec.Target{}, err
	}
	if a.Kind == wm.KindShell {
		if err := slotAllowed(c, a.Slot); err != nil {
			return "", slotspec.Target{}, err
		}
		return world, slotspec.Target{Slot: a.Slot}, nil
	}
	if err := targetAllowed(c, a, "over"); err != nil && targetAllowed(c, a, "inline") != nil {
		return "", slotspec.Target{}, err
	}
	if a.Window == "" {
		a.Window = string(c.UIOwner()) + "/" + a.Short
	}
	return world, slotspec.Target{Window: a.Window, Region: a.Region}, nil
}

// specJSON turns a spec of plain values into the JSON the shared checks read: a function becomes
// {"$cb": n}, n its place (from 1) in the returned list.
func specJSON(spec any) (json.RawMessage, []slotspec.Func, error) {
	var fns []slotspec.Func
	var fix func(v any) any
	fix = func(v any) any {
		switch x := v.(type) {
		case Func:
			fns = append(fns, x)
			return map[string]any{"$cb": float64(len(fns))}
		case map[string]any:
			o := make(map[string]any, len(x))
			for k, e := range x {
				o[k] = fix(e)
			}
			return o
		case []any:
			o := make([]any, len(x))
			for i, e := range x {
				o[i] = fix(e)
			}
			return o
		}
		return v
	}
	// a Lua table has no type until it has members: an empty items is the empty list
	if m, ok := spec.(map[string]any); ok {
		if it, ok := m["items"].(map[string]any); ok && len(it) == 0 {
			m["items"] = []any{}
		}
	}
	b, err := json.Marshal(fix(spec))
	return b, fns, err
}

func modeOf(spec any) string {
	if m, ok := spec.(map[string]any); ok {
		if s, _ := m["mode"].(string); s != "" {
			return s
		}
	}
	return "inline"
}

func targetPut(c Ctx, a wm.Address, id string, spec any, hasSpec bool, opts any) (any, error) {
	reg, err := slotRegistry(c)
	if err != nil {
		return nil, err
	}
	mode := modeOf(spec)
	if a.Kind == wm.KindShell {
		mode = ""
	}
	w, t, err := resolveTarget(c, a, opts, mode, true)
	if err != nil {
		return nil, err
	}
	pkg := strings.TrimPrefix(c.Owner(), "pkg:")
	if f := c.Hosts().ScreenItems; f != nil && !f(w, pkg) {
		return nil, WrapPermission("on-screen items are switched off for %s (Package Manager, \"On-screen items\")", pkg)
	}
	if !slotspec.ValidID(id) || !hasSpec {
		return nil, errors.New("slot.set: (id, spec) expected; id: letters, digits . _ -, up to 64")
	}
	owner := c.OwnerKey()
	prev := reg.Get(owner, w, t.Key(), id)
	if prev == nil {
		n, nw := reg.Count(owner, w, t.Key())
		if n >= slotspec.MaxSlotEntries {
			return nil, fmt.Errorf("slot.set: a package may own %d entries in a slot", slotspec.MaxSlotEntries)
		}
		if t.Window != "" && nw >= slotspec.MaxWindowItems {
			return nil, fmt.Errorf("target.put: a package may hold %d items on windows in a world", slotspec.MaxWindowItems)
		}
	}
	raw, fns, err := specJSON(spec)
	if err != nil {
		return nil, fmt.Errorf("slot.set: %v", err)
	}
	sw, so := c.SurfaceOwner()
	env := slotspec.Env{Official: c.Official(), Surface: func(sid int) (int, int, error) {
		st := c.Hosts().Surfaces
		if st == nil {
			return 0, 0, errors.New("no surfaces")
		}
		s, err := st.Lookup(sw, so, gfx.SurfaceID(sid))
		if err != nil {
			return 0, 0, err
		}
		w, h := s.Size()
		return w, h, nil
	}}
	var pp *slotspec.Parsed
	if prev != nil {
		pp = prev.P
	}
	p, err := slotspec.Parse(env, pkg, w, t, id, raw, pp)
	if err != nil {
		return nil, err
	}
	rec := &slotspec.Rec{Owner: owner, Scope: c.Scope(), Active: c.Active, P: p, Fns: fns, SurfaceWorld: sw, SurfaceOwner: so}
	if prev != nil && len(fns) == 0 && p.View.Layout != nil && prev.P.View.Layout != nil {
		rec.Fns = prev.Fns // a bindings-only update keeps the callbacks
	}
	st := c.State()
	if st["slotsOwner"] == nil {
		st["slotsOwner"] = true
		scope := c.Scope()
		c.OnClose(func() { reg.Drop(func(r *slotspec.Rec) bool { return r.Owner == owner && r.Scope == scope }) })
	}
	reg.Put(rec)
	return nil, nil
}

func targetRemove(c Ctx, a wm.Address, id string, opts any) (any, error) {
	reg, err := slotRegistry(c)
	if err != nil {
		return nil, err
	}
	w, t, err := resolveTargetLoose(c, a, opts)
	if err != nil {
		return nil, err
	}
	return reg.Remove(c.OwnerKey(), w, t.Key(), id), nil
}

// targetList lists this package's entries on a (all the shell ones when a is nil, for the slot API).
func targetList(c Ctx, a *wm.Address, opts any) (any, error) {
	reg, err := slotRegistry(c)
	if err != nil {
		return nil, err
	}
	var (
		w   string
		t   slotspec.Target
		key string
	)
	if a != nil {
		w, t, err = resolveTargetLoose(c, *a, opts)
		key = t.Key()
	} else {
		w, err = targetWorld(c, wm.Address{Kind: wm.KindShell}, opts)
		if err == nil {
			err = c.Check("ui:slot")
			if err != nil && c.Check("ui:bar") == nil {
				err = nil
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return reg.Owned(c.OwnerKey(), w, key, a == nil), nil
}

func parseAddr(s string) (wm.Address, error) { return wm.ParseAddress(s) }

func shellAddr(slot string) wm.Address { return wm.Address{Kind: wm.KindShell, Slot: slot} }

func init() {
	const slotPerm = "ui:slot:<slot> (blank ui:slot: any slot; ui:bar suffices for input.above; client-level: also ui:worlds)"
	const barPerm = "ui:bar (or ui:slot; the exact forms ui:bar:input.above and ui:slot:input.above work too; client-level: also ui:worlds)"
	optsP := Param{Name: "opts", Type: "object", Optional: true}
	Register(
		&Entry{Path: "ui.slot.slots", Kind: Sync, Result: "array",
			PermDoc: "none",
			Doc:     "The slots this front end lays out for scripts: input.above, input.below, status.left, status.right, header.right (none on a front end without them).",
			Handler: func(c Ctx, _ Args) (any, error) { return wm.SlotsOf(slotFront(c)), nil }},
		&Entry{Path: "ui.slot.set", Kind: Sync, Params: []Param{{Name: "slot", Type: "string"}, {Name: "id", Type: "string"}, {Name: "spec", Type: "object"}, optsP}, Result: "", Effects: true, Tier: Shaped, Shapes: []string{"options", "callback"},
			PermDoc: slotPerm,
			Doc:     "Puts or replaces this package's entry id in a shell slot (sugar for wpmu.ui.target(\"shell:<slot>\").put(id, spec, opts)). spec is buttons {title?, order?, items: [{id, label, hint?, icon?, primary?, disabled?, run, group?, role?, hue?, active?, menu?, fold?} or {id, kind: \"divider\"|\"spacer\"}], variant?, caption?, fill?, wrap?, density?, height?}, or a layout {title?, order?, layout: \"<hbox>...</hbox>\", bindings?, onEvent?} (a click on a button calls onEvent({id, event: \"click\"}); {bindings} alone updates the existing entry), or a canvas. Limits: 4 entries per package per slot, 64 items, labels 1 to 24 characters, a layout of up to 8 KiB, 64 elements and depth 6, 64 bindings. A package may change a world's slots about ten times a second; changes inside that window are coalesced. Entries are not kept: a package fills them again when the world connects. Callbacks run only by the player's click.",
			Handler: func(c Ctx, a Args) (any, error) {
				return targetPut(c, shellAddr(a.Str(0)), a.Str(1), a.at(2), a.Has(2), a.at(3))
			}},
		&Entry{Path: "ui.slot.remove", Kind: Sync, Params: []Param{{Name: "slot", Type: "string"}, {Name: "id", Type: "string"}, optsP}, Result: "boolean", Effects: true,
			PermDoc: slotPerm,
			Doc:     "Removes this package's entry id from a slot; true when it existed. Options {world} (client-level extensions).",
			Handler: func(c Ctx, a Args) (any, error) { return targetRemove(c, shellAddr(a.Str(0)), a.Str(1), a.at(2)) }},
		&Entry{Path: "ui.slot.list", Kind: Sync, Params: []Param{optsP}, Result: "array",
			PermDoc: slotPerm,
			Doc:     "This package's slot entries in the world as [{slot, id, title, order, items | layout, ...}].",
			Handler: func(c Ctx, a Args) (any, error) { return targetList(c, nil, a.at(0)) }},
		&Entry{Path: "ui.bar.set", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}, {Name: "spec", Type: "object"}, optsP}, Result: "", Effects: true, Tier: Shaped, Shapes: []string{"options", "callback"},
			PermDoc: barPerm,
			Doc:     "wpmu.ui.slot.set('input.above', id, spec, opts): a row of buttons above the input line.",
			Handler: func(c Ctx, a Args) (any, error) {
				return targetPut(c, shellAddr(slotspec.InputAbove), a.Str(0), a.at(1), a.Has(1), a.at(2))
			}},
		&Entry{Path: "ui.bar.remove", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}, optsP}, Result: "boolean", Effects: true,
			PermDoc: barPerm,
			Doc:     "wpmu.ui.slot.remove('input.above', id, opts); true when it existed.",
			Handler: func(c Ctx, a Args) (any, error) {
				return targetRemove(c, shellAddr(slotspec.InputAbove), a.Str(0), a.at(1))
			}},
		&Entry{Path: "ui.bar.list", Kind: Sync, Params: []Param{optsP}, Result: "array",
			PermDoc: barPerm,
			Doc:     "This package's entries in the input.above slot.",
			Handler: func(c Ctx, a Args) (any, error) {
				s := shellAddr(slotspec.InputAbove)
				return targetList(c, &s, a.at(0))
			}},
		&Entry{Path: "ui._raw.target.put", Kind: Sync, Params: []Param{{Name: "address", Type: "string"}, {Name: "id", Type: "string"}, {Name: "spec", Type: "object"}, optsP}, Result: "", Effects: true, Tier: Shaped, Shapes: []string{"options", "callback"},
			PermDoc: "ui:slot:<slot> for a shell slot; ui:overlay for own windows and those of the same namespace; ui:overlay.cover for the text area with mode over; ui:overlay.other:<window> for another package's window",
			Doc:     "Internal under wpmu.ui.target(address).put(id, spec, opts): adds or replaces this package's item on the address. spec is the slot spec plus, for a window or region: mode (inline, edge or over), anchor (nw n ne w c e sw s se fill), size {w, h} (pixels or \"30%\"), opacity (0.05 to 1), interactive (over only) and title (required for a window item unless a canvas gives alt); canvas is {surface: <id of the package's own gfx.sketch surface>, alt (required), hit: [{id, x, y, w, h, label}]}.",
			Handler: func(c Ctx, a Args) (any, error) {
				ad, err := parseAddr(a.Str(0))
				if err != nil {
					return nil, err
				}
				return targetPut(c, ad, a.Str(1), a.at(2), a.Has(2), a.at(3))
			}},
		&Entry{Path: "ui._raw.target.remove", Kind: Sync, Params: []Param{{Name: "address", Type: "string"}, {Name: "id", Type: "string"}, optsP}, Result: "boolean", Effects: true,
			PermDoc: "as put",
			Doc:     "Internal under wpmu.ui.target(address).remove(id, opts): removes this package's item; true when it existed.",
			Handler: func(c Ctx, a Args) (any, error) {
				ad, err := parseAddr(a.Str(0))
				if err != nil {
					return nil, err
				}
				return targetRemove(c, ad, a.Str(1), a.at(2))
			}},
		&Entry{Path: "ui._raw.target.list", Kind: Sync, Params: []Param{{Name: "address", Type: "string"}, optsP}, Result: "array",
			PermDoc: "as put",
			Doc:     "Internal under wpmu.ui.target(address).list(opts): this package's items on the address.",
			Handler: func(c Ctx, a Args) (any, error) {
				ad, err := parseAddr(a.Str(0))
				if err != nil {
					return nil, err
				}
				return targetList(c, &ad, a.at(1))
			}},
		&Entry{Path: "ui._raw.target.need", Kind: Sync, Params: []Param{{Name: "address", Type: "string"}, {Name: "mode", Type: "string", Optional: true}}, Result: "object",
			PermDoc: "none",
			Doc:     "Internal under wpmu.ui.target(address).need(mode): the permission the target needs: {permission, describe, warning, warningLevel}.",
			Handler: func(c Ctx, a Args) (any, error) {
				ad, err := parseAddr(a.Str(0))
				if err != nil {
					return nil, err
				}
				need := targetNeeds(c, ad, a.Str(1))
				lvl, warn := perm.Warning(perm.Principal{Official: c.Official()}, need)
				desc := "Put items on " + ad.Target()
				if need != perm.UIOverlay && strings.HasPrefix(string(need), "ui:overlay.other:") {
					desc = "Draw over the window " + ad.Window + " of another package"
				}
				return map[string]any{"permission": string(need), "describe": desc, "warning": warn, "warningLevel": int(lvl)}, nil
			}},
		&Entry{Path: "ui.targets", Kind: Sync, Params: []Param{optsP}, Result: "object",
			PermDoc: "none",
			Doc:     "What this front end supports for on-screen items: {front, shell: {<slot>: {status, ...}}, window, modes, content forms}.",
			Handler: func(c Ctx, _ Args) (any, error) { return wm.TargetsOf(slotFront(c)), nil }},
		&Entry{Path: "ui.windows", Kind: Sync, Params: []Param{{Name: "opts", Type: "any", Optional: true}}, Result: "array",
			PermDoc: "none (a client-level extension naming another world also needs ui:worlds)",
			Doc:     "The open windows of this world (opts {world} or a world name: a client-level extension may name another): [{key, name, owner, title, regions}].",
			Handler: func(c Ctx, a Args) (any, error) {
				world := c.World()
				n := ""
				switch o := a.at(0).(type) {
				case string:
					n = o
				case map[string]any:
					n, _ = o["world"].(string)
				}
				if n != "" && n != world {
					if !c.ClientLevel() {
						return nil, WrapPermission("a world package sees its own world's windows only")
					}
					if err := c.Check("ui:worlds"); err != nil {
						return nil, err
					}
					world = worldByNameOrID(c, n)
				}
				m := c.WMFor(world)
				if m == nil {
					return []wm.WindowRef{}, nil
				}
				return m.WindowRefs(), nil
			}},
	)
}

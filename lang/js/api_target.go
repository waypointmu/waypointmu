// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.target: one addressing model for everything a script puts on screen (docs/design 38,
// docs/design/ui-surfaces). An ITEM is attached to a TARGET:
//
//	wpmu.ui.target(addr).put(id, spec, opts?)    add or replace this package's item id
//	wpmu.ui.target(addr).remove(id, opts?)       true when it existed
//	wpmu.ui.target(addr).list(opts?)             this package's items on the target
//	wpmu.ui.target(addr).need(mode?)             the permission string the target needs
//	wpmu.ui.target(addr).request(why?)           ask the player for that permission (a promise)
//	wpmu.ui.targets()                            what this front end supports (per slot, mode, content form)
//	wpmu.ui.windows(opts?)                       the open windows: key, name, owner, title, regions
//
// Addresses (ui/wm/address.go): [scope/]shell:<slot> | window:<key>[#<region>]; scope is "world:<w>/"
// or "client/"; the text area is window:textport (aliases console, main); a window key is
// <owner>/<id> (pkg:waypointmu/waypoint-room/room, user/side, game/frame.side); a bare id is the
// caller's own window. The bracket form world[<name|id>].window[<name>].region[<name>] is read as
// the same address. wpmu.ui.slot.* and wpmu.ui.bar.* are sugar for target("shell:<slot>").
//
// spec is the slot spec (items, layout or canvas) plus, for a window or region: mode ("inline",
// "edge" or "over"; shell slots are inline), anchor (nw n ne w c e sw s se fill), size {w, h}
// (pixels or "30%"), opacity (0 to 1; a head draws an over item at 0.85 at most unless the player allows overlays to dim the text), interactive (over only: the whole
// item takes clicks; default click-through except its buttons and hit regions) and title (the
// label: required for a window item, unless a canvas gives alt). canvas is {surface: <id of the
// package's own gfx.sketch surface>, alt (required), hit: [{id, x, y, w, h, label}]}.
//
// Permissions decide by WHAT is targeted (perm/warn.go): a shell slot needs ui:slot:<slot>; own
// windows and those of the same namespace ui:overlay; the text area with mode over
// ui:overlay.cover (inline and edge on it need ui:overlay); another namespace's window
// ui:overlay.other:<window key>[#<region>]. The blank ui:slot, ui:bar and ui:overlay.other cover
// any target of their kind. Nothing a game sends (GMCP+, a game line, an OOB message) can create,
// move or remove an item: the only way in is this API, called by code the player installed.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// AllWorlds is the World of an entry a client-level extension put under "client/": every world shows it.
const AllWorlds = "*"

// Limits of items on windows.
const (
	MaxWindowItems   = 16 // attached items per package per world
	MaxCanvasPixels  = 1_000_000
	MaxCanvasHits    = 4
	maxHitLabel      = 64
	maxCanvasAlt     = 200
	maxHitAreaPct    = 25   // of the surface
	MaxOverPct       = 50   // of the region, per item
	MaxOverOpacity   = 0.85 // what a head draws an over item at, unless the player allows dimming the text
	canvasFrameEvery = 33   // ms: 30 frames a second
)

var anchors = map[string]bool{"nw": true, "n": true, "ne": true, "w": true, "c": true, "e": true, "sw": true, "s": true, "se": true, "fill": true}

// slotTarget is where an entry is attached, resolved: a shell slot, or a window (the canonical key)
// with an optional region.
type slotTarget struct {
	Slot   string
	Window string
	Region string
}

func (t slotTarget) target() string {
	if t.Slot != "" {
		return "shell:" + t.Slot
	}
	s := "window:" + t.Window
	if t.Region != "" {
		s += "#" + t.Region
	}
	return s
}

// keyTarget is what the entry's map key uses: the slot name for shell entries, else the address.
func (t slotTarget) keyTarget() string {
	if t.Slot != "" {
		return t.Slot
	}
	return t.target()
}

func (a args) at(i int) json.RawMessage {
	if i < len(a) {
		return a[i]
	}
	return nil
}

// slotOpts are the fields of a spec that place an item on a window or region.
type slotOpts struct {
	Mode        string          `json:"mode"`
	Anchor      string          `json:"anchor"`
	Size        json.RawMessage `json:"size"`
	Opacity     *float64        `json:"opacity"`
	Interactive bool            `json:"interactive"`
}

func parseLen(raw json.RawMessage, what string) (*SlotLen, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil {
		if math.IsNaN(n) || n < 8 || n > 4096 {
			return nil, fmt.Errorf("slot.set: size.%s is 8 to 4096 pixels", what)
		}
		return &SlotLen{Px: n}, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && strings.HasSuffix(s, "%") {
		var p float64
		if _, err := fmt.Sscanf(strings.TrimSuffix(s, "%"), "%g", &p); err == nil && p >= 1 && p <= 100 {
			return &SlotLen{Pct: p}, nil
		}
	}
	return nil, fmt.Errorf("slot.set: size.%s is a number of pixels or a percentage like \"30%%\"", what)
}

// apply checks the placement fields and copies them into the entry view. For a shell entry only
// mode "inline" is meaningful.
func (o slotOpts) apply(v *SlotEntry, t slotTarget, canvas bool, title string) error {
	shell := t.Slot != ""
	mode := o.Mode
	if mode == "" {
		mode = "inline"
	}
	switch mode {
	case "inline", "edge", "over":
	default:
		return fmt.Errorf("slot.set: mode is \"inline\", \"edge\" or \"over\", not %q", mode)
	}
	if shell {
		if mode != "inline" || o.Anchor != "" || len(o.Size) > 0 || o.Opacity != nil || o.Interactive {
			return errors.New("slot.set: a shell slot takes items, a layout or a canvas; mode, anchor, size, opacity and interactive are for windows (wpmu.ui.target(\"window:...\"))")
		}
		return nil
	}
	v.Mode = mode
	if o.Anchor != "" {
		if !anchors[o.Anchor] {
			return fmt.Errorf("slot.set: anchor is one of nw n ne w c e sw s se fill, not %q", o.Anchor)
		}
		v.Anchor = o.Anchor
	}
	if len(o.Size) > 0 && string(o.Size) != "null" {
		var sz struct{ W, H json.RawMessage }
		if json.Unmarshal(o.Size, &sz) != nil {
			return errors.New("slot.set: size is {w, h}")
		}
		w, err := parseLen(sz.W, "w")
		if err != nil {
			return err
		}
		h, err := parseLen(sz.H, "h")
		if err != nil {
			return err
		}
		for _, l := range []*SlotLen{w, h} {
			if l != nil && l.Pct > MaxOverPct && mode == "over" {
				return fmt.Errorf("slot.set: an item drawn over a window is at most %d percent of it", MaxOverPct)
			}
		}
		v.Size = &SlotSize{W: w, H: h}
	}
	if o.Opacity != nil {
		op := *o.Opacity
		if math.IsNaN(op) || op < 0.05 || op > 1 {
			return errors.New("slot.set: opacity is 0.05 to 1")
		}
		v.Opacity = op
	}
	if o.Interactive {
		if mode != "over" {
			return errors.New("slot.set: interactive is for mode \"over\"")
		}
		v.Interactive = true
	}
	if title == "" && !canvas {
		return errors.New("slot.set: an item on a window needs a title (its label for the owner badge and screen readers)")
	}
	return nil
}

// parseCanvas checks a canvas spec: the package's own surface (by id), required alt, hit regions.
// It returns the view, the hit ids (the layout form's "buttons") and the surface.
func (r *Realm) parseCanvas(world string, raw json.RawMessage) (*SlotCanvas, map[string]bool, int, error) {
	var in struct {
		Surface int       `json:"surface"`
		Alt     string    `json:"alt"`
		Hit     []SlotHit `json:"hit"`
	}
	if json.Unmarshal(raw, &in) != nil || in.Surface == 0 {
		return nil, nil, 0, errors.New("canvas: {surface: <the id of one of your gfx.sketch surfaces>, alt, hit?}")
	}
	alt := cleanBarText(in.Alt)
	if alt == "" || utf8.RuneCountInString(alt) > maxCanvasAlt {
		return nil, nil, 0, fmt.Errorf("canvas: alt is required: 1 to %d characters of text a screen reader says instead of the drawing", maxCanvasAlt)
	}
	ow, on := gfxOwner(r)
	_ = world
	s, err := r.rt.rs.surfaces.Lookup(ow, on, gfxSurfaceID(in.Surface))
	if err != nil {
		return nil, nil, 0, errors.New("canvas: no such surface (it must be one of this package's open wpmu.gfx.sketch surfaces)")
	}
	w, h := s.Size()
	if w*h > MaxCanvasPixels {
		return nil, nil, 0, fmt.Errorf("canvas: a canvas on screen is at most %d pixels (1 megapixel); make a smaller surface", MaxCanvasPixels)
	}
	if len(in.Hit) > MaxCanvasHits {
		return nil, nil, 0, fmt.Errorf("canvas: up to %d hit regions", MaxCanvasHits)
	}
	hits := map[string]bool{}
	area := 0.0
	for i := range in.Hit {
		hh := &in.Hit[i]
		hh.Label = cleanBarText(hh.Label)
		if !sectionIDRe.MatchString(hh.ID) || hits[hh.ID] {
			return nil, nil, 0, fmt.Errorf("canvas: hit id %q: letters, digits . _ -, and distinct", hh.ID)
		}
		if hh.Label == "" || utf8.RuneCountInString(hh.Label) > maxHitLabel {
			return nil, nil, 0, fmt.Errorf("canvas: a hit region needs a label of 1 to %d characters", maxHitLabel)
		}
		for _, f := range []float64{hh.X, hh.Y, hh.W, hh.H} {
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, nil, 0, errors.New("canvas: hit regions are finite numbers")
			}
		}
		if hh.W <= 0 || hh.H <= 0 || hh.X < 0 || hh.Y < 0 || hh.X+hh.W > float64(w) || hh.Y+hh.H > float64(h) {
			return nil, nil, 0, fmt.Errorf("canvas: hit region %q lies outside the %dx%d surface", hh.ID, w, h)
		}
		hits[hh.ID] = true
		area += hh.W * hh.H
	}
	if area > float64(w*h)*maxHitAreaPct/100 {
		return nil, nil, 0, fmt.Errorf("canvas: hit regions may cover at most %d percent of the canvas, so it cannot make what is under it unclickable", maxHitAreaPct)
	}
	return &SlotCanvas{Surface: in.Surface, W: w, H: h, Alt: alt, Hit: in.Hit}, hits, in.Surface, nil
}

// targetWorld resolves the world a call is for from the address scope and opts {world}, as
// arrangementTarget does: a world package acts on its own world only; a client-level extension
// names the world (and needs ui:worlds), or uses scope "client/" for every world.
func (r *Realm) targetWorld(a wm.Address, opts json.RawMessage) (string, error) {
	var o struct {
		World string `json:"world"`
	}
	if len(opts) > 0 && string(opts) != "null" {
		if err := json.Unmarshal(opts, &o); err != nil {
			return "", errors.New("target: options {world?} expected")
		}
	}
	if a.Scope == wm.ScopeClient {
		if !r.clientLevel() {
			return "", fmt.Errorf("%w: client/ addresses are for client-level extensions", errPermission)
		}
		if err := r.check(perm.UIWorlds); err != nil {
			return "", err
		}
		return AllWorlds, nil
	}
	named := o.World
	if a.Scope == wm.ScopeWorld {
		named = r.worldByNameOrID(a.World)
		if o.World != "" && o.World != named {
			return "", errors.New("target: the address and the options name different worlds")
		}
	}
	world := r.rt.world
	if named != "" && named != world {
		if !r.clientLevel() {
			return "", fmt.Errorf("%w: a world package acts on its own world only", errPermission)
		}
		if err := r.check(perm.UIWorlds); err != nil {
			return "", err
		}
		world = named
	} else if r.clientLevel() {
		return "", errors.New("target: a client-level extension names the world: world:<name>/... or {world}")
	}
	if world == "" || len(world) > maxWorldName || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New("target: a world name expected")
	}
	if pm := r.rt.rs.o.Perm; pm != nil && world != r.rt.world && pm.ScriptsOff(world) {
		return "", fmt.Errorf("%w: scripts are off in %s", errPermission, world)
	}
	return world, nil
}

// worldByNameOrID turns a world's id into its name when the host knows it.
func (r *Realm) worldByNameOrID(s string) string {
	if h := r.rt.rs.o.Worlds; h != nil {
		for _, w := range h.Worlds() {
			if w.Name == s {
				return s
			}
		}
		for _, w := range h.Worlds() {
			if w.ID == s {
				return w.Name
			}
		}
	}
	return s
}

// ownsOrShares reports whether the window owner is this package or one in its namespace.
func (r *Realm) ownsOrShares(owner string) bool {
	if owner == string(r.uiOwner()) {
		return true
	}
	if !strings.HasPrefix(owner, "pkg:") && !strings.HasPrefix(owner, "ext:") {
		return false // the player's own windows, Mudlet's and the game's are nobody's namespace
	}
	ns := perm.Namespace(r.id)
	return ns != "" && wm.NamespaceOfOwner(owner) == ns
}

// targetNeeds is the permission an address needs for mode: what decides is the target.
func (r *Realm) targetNeeds(a wm.Address, mode string) perm.Capability {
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
	if r.ownsOrShares(owner) {
		return perm.UIOverlay
	}
	return perm.OverlayOtherCap(a.Window, a.Region)
}

// targetAllowed checks the permission for a (the shell's ui:bar fallback for input.above included).
func (r *Realm) targetAllowed(a wm.Address, mode string) error {
	if a.Kind == wm.KindShell {
		return r.slotAllowed(a.Slot)
	}
	c := r.targetNeeds(a, mode)
	if c == perm.UIOverlay || c == perm.UIOverlayCover {
		return r.check(c)
	}
	if err := r.check(c); err != nil {
		return fmt.Errorf("%w (it puts items on the window %s of another package: ask with wpmu.ui.target(%q).request())", err, a.Window, a.String())
	}
	return nil
}

// resolveTarget parses and resolves addr, checks permission and the front end: the one place an
// address is read for a call. mode is the item's mode ("" for remove and list).
func (r *Realm) resolveTarget(a wm.Address, opts json.RawMessage, mode string, needPerm bool) (string, slotTarget, error) {
	world, err := r.targetWorld(a, opts)
	if err != nil {
		return "", slotTarget{}, err
	}
	if needPerm {
		if err := r.targetAllowed(a, mode); err != nil {
			return "", slotTarget{}, err
		}
	}
	caps := wm.TargetsOf(r.arrangementFront())
	if a.Kind == wm.KindShell {
		if len(wm.SlotsOf(r.arrangementFront())) == 0 {
			return "", slotTarget{}, fmt.Errorf("slot: the %q slot is %w", a.Slot, caps.Shell[a.Slot].Need("it"))
		}
		for _, s := range wm.SlotsOf(r.arrangementFront()) {
			if s == a.Slot {
				return world, slotTarget{Slot: a.Slot}, nil
			}
		}
		return "", slotTarget{}, fmt.Errorf("slot.set: no slot %q here (wpmu.ui.slot.slots() lists them)", a.Slot)
	}
	if err := caps.Window.Need("items on windows"); err != nil {
		return "", slotTarget{}, err
	}
	if mode != "" {
		if err := caps.Modes[mode].Need("mode " + mode); err != nil {
			return "", slotTarget{}, err
		}
	}
	if world == AllWorlds {
		return "", slotTarget{}, errors.New("target: client/ is for shell slots; name a world for a window")
	}
	m, _ := r.arrangementWM(world)
	if m == nil {
		return "", slotTarget{}, errors.New("target: this world has no windows yet")
	}
	ra, _, err := wm.ResolveWindow(m.WindowRefs(), a, string(r.uiOwner()))
	if err != nil {
		return "", slotTarget{}, err
	}
	return world, slotTarget{Window: ra.Window, Region: ra.Region}, nil
}

func parseAddr(s string) (wm.Address, error) {
	a, err := wm.ParseAddress(s)
	if err != nil {
		return a, err
	}
	return a, nil
}

// modeOf reads "mode" from a spec without checking the rest.
func modeOf(spec json.RawMessage) string {
	var m struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(spec, &m)
	if m.Mode == "" {
		return "inline"
	}
	return m.Mode
}

func (r *Realm) targetPut(a wm.Address, spec json.RawMessage, args args, idAt, optsAt int) (any, error) {
	mode := modeOf(spec)
	if a.Kind == wm.KindShell {
		mode = ""
	}
	w, t, err := r.resolveTarget(a, args.at(optsAt), mode, true)
	if err != nil {
		return nil, err
	}
	if f := r.rt.rs.o.ScreenItems; f != nil && !f(w, r.id) {
		return nil, fmt.Errorf("%w: on-screen items are switched off for %s (Package Manager, \"On-screen items\")", errPermission, r.id)
	}
	id := args.str(idAt)
	if !sectionIDRe.MatchString(id) || len(args) < idAt+2 {
		return nil, errors.New("slot.set: (id, spec) expected; id: letters, digits . _ -, up to 64")
	}
	kt := t.keyTarget()
	k := slotKey(w, kt, id)
	prev, replace := r.bars[k]
	if !replace {
		n, nw := 0, 0
		for _, e := range r.bars {
			if e.view.World == w && e.view.keyTarget() == kt {
				n++
			}
			if e.view.World == w && e.view.Window != "" {
				nw++
			}
		}
		if n >= MaxSlotEntries {
			return nil, fmt.Errorf("slot.set: a package may own %d entries in a slot", MaxSlotEntries)
		}
		if t.Window != "" && nw >= MaxWindowItems {
			return nil, fmt.Errorf("target.put: a package may hold %d items on windows in a world", MaxWindowItems)
		}
	}
	e, err := parseSlotEntry(r, w, t, id, spec, prev)
	if err != nil {
		return nil, err
	}
	if r.bars == nil {
		r.bars = map[string]*slotEntry{}
	}
	r.bars[k] = e
	r.rt.rs.slotChanged(w)
	return nil, nil
}

func (r *Realm) targetRemove(a wm.Address, id string, args args, optsAt int) (any, error) {
	w, t, err := r.resolveTargetLoose(a, args.at(optsAt))
	if err != nil {
		return nil, err
	}
	k := slotKey(w, t.keyTarget(), id)
	if _, ok := r.bars[k]; !ok {
		return false, nil
	}
	delete(r.bars, k)
	r.rt.rs.slotChanged(w)
	return true, nil
}

// resolveTargetLoose is resolveTarget for remove and list: the permission is checked as for put,
// but a window that has closed since is not an error (its items are gone with it).
func (r *Realm) resolveTargetLoose(a wm.Address, opts json.RawMessage) (string, slotTarget, error) {
	world, err := r.targetWorld(a, opts)
	if err != nil {
		return "", slotTarget{}, err
	}
	if a.Kind == wm.KindShell {
		if err := r.slotAllowed(a.Slot); err != nil {
			return "", slotTarget{}, err
		}
		return world, slotTarget{Slot: a.Slot}, nil
	}
	if err := r.targetAllowed(a, "over"); err != nil && r.targetAllowed(a, "inline") != nil {
		return "", slotTarget{}, err
	}
	if a.Window == "" {
		a.Window = string(r.uiOwner()) + "/" + a.Short
	}
	return world, slotTarget{Window: a.Window, Region: a.Region}, nil
}

// targetList lists this package's entries on a (all of them when a is nil, for the slot API).
func (r *Realm) targetList(a *wm.Address, args args, optsAt int) (any, error) {
	var (
		w   string
		t   slotTarget
		err error
	)
	if a != nil {
		w, t, err = r.resolveTargetLoose(*a, args.at(optsAt))
	} else {
		w, err = r.targetWorld(wm.Address{Kind: wm.KindShell}, args.at(optsAt))
		if err == nil {
			err = r.check(perm.UISlot)
			if err != nil && r.check(perm.UIBar) == nil {
				err = nil
			}
		}
	}
	if err != nil {
		return nil, err
	}
	out := []SlotEntry{}
	for _, b := range r.bars {
		if b.view.World != w {
			continue
		}
		if a != nil && b.view.keyTarget() != t.keyTarget() {
			continue
		}
		if a == nil && b.view.Slot == "" {
			continue // the slot API lists shell entries
		}
		out = append(out, b.view)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Target != out[j].Target {
			return out[i].Target < out[j].Target
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

var targetAPI = []APIEntry{
	{"ui._raw.target.put", Sync, []string{"address", "id", "spec", "opts"}},
	{"ui._raw.target.remove", Sync, []string{"address", "id", "opts"}},
	{"ui._raw.target.list", Sync, []string{"address", "opts"}},
	{"ui._raw.target.need", Sync, []string{"address", "mode"}},
	{"ui.targets", Sync, []string{"opts"}},
	{"ui.windows", Sync, []string{"opts"}},
}

// targetPrelude defines wpmu.ui.target(address): a frozen handle over the raw calls.
const targetPrelude = `put("ui.target", (address) => {
  const addr = String(address);
  const raw = wpmu.ui._raw.target;
  return Object.freeze({
    address: addr,
    put: (id, spec, opts) => raw.put(addr, id, spec, opts),
    remove: (id, opts) => raw.remove(addr, id, opts),
    list: (opts) => raw.list(addr, opts),
    need: (mode) => raw.need(addr, mode),
    request: (why, mode) => { const n = raw.need(addr, mode); return wpmu.perm.request(n.permission, (n.describe ? n.describe + ". " : "") + (why || "")); },
  });
});
`

func init() {
	API = append(API, targetAPI...)
	syncFns["ui._raw.target.put"] = func(r *Realm, a args) (any, error) {
		ad, err := parseAddr(a.str(0))
		if err != nil {
			return nil, err
		}
		return r.targetPut(ad, a.at(2), a, 1, 3)
	}
	syncFns["ui._raw.target.remove"] = func(r *Realm, a args) (any, error) {
		ad, err := parseAddr(a.str(0))
		if err != nil {
			return nil, err
		}
		return r.targetRemove(ad, a.str(1), a, 2)
	}
	syncFns["ui._raw.target.list"] = func(r *Realm, a args) (any, error) {
		ad, err := parseAddr(a.str(0))
		if err != nil {
			return nil, err
		}
		return r.targetList(&ad, a, 1)
	}
	syncFns["ui._raw.target.need"] = func(r *Realm, a args) (any, error) {
		ad, err := parseAddr(a.str(0))
		if err != nil {
			return nil, err
		}
		mode := a.str(1)
		c := r.targetNeeds(ad, mode)
		lvl, warn := perm.Warning(r.owner, c)
		desc := "Put items on " + ad.Target()
		if c != perm.UIOverlay && strings.HasPrefix(string(c), "ui:overlay.other:") {
			desc = "Draw over the window " + ad.Window + " of another package"
		}
		return map[string]any{"permission": string(c), "describe": desc, "warning": warn, "warningLevel": int(lvl)}, nil
	}
	syncFns["ui.targets"] = func(r *Realm, a args) (any, error) {
		return wm.TargetsOf(r.arrangementFront()), nil
	}
	syncFns["ui.windows"] = func(r *Realm, a args) (any, error) {
		world := r.rt.world
		n := a.str(0) // a world name, or {world}
		if len(a) > 0 && len(a[0]) > 0 && a[0][0] == '{' {
			var o struct {
				World string `json:"world"`
			}
			_ = json.Unmarshal(a[0], &o)
			n = o.World
		}
		if n != "" && n != world {
			if !r.clientLevel() {
				return nil, fmt.Errorf("%w: a world package sees its own world's windows only", errPermission)
			}
			if err := r.check(perm.UIWorlds); err != nil {
				return nil, err
			}
			world = r.worldByNameOrID(n)
		}
		m, _ := r.arrangementWM(world)
		if m == nil {
			return []wm.WindowRef{}, nil
		}
		return m.WindowRefs(), nil
	}
}

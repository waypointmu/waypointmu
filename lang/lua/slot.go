// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// slot.go: wpmu.ui.slot and wpmu.ui.bar for Lua, the same names, specs, limits, permissions and
// "not available" behaviour as the JavaScript ones (lang/js api_slot.go; the checks are
// lang/slotspec). Places the shell lays out for scripts outside the window manager: a row of
// buttons above the input line, small items in the status bar, a strip in a corner of the game.
// Needs ui:slot (wpmu.ui.bar needs ui:bar or ui:slot). A front end without those places answers
// "not available on this front end" and slots() is {}.
//
//	wpmu.ui.slot.slots()                       -> {"input.above", ...}
//	wpmu.ui.slot.set(slot, id, spec [, opts])  -> true, or nil and a message
//	wpmu.ui.slot.remove(slot, id [, opts])     -> true when it existed
//	wpmu.ui.slot.list([opts])                  -> this script's entries: {{slot, id, ...}}
//	wpmu.ui.bar.set(id, spec [, opts]) / remove(id [, opts]) / list([opts])   slot "input.above"
//
// spec is EITHER buttons {title=, order=, items = {{id=, label=, hint=, icon=, primary=,
// disabled=, run = fn}}} OR a layout {title=, order=, layout = "<hbox>...</hbox>", bindings = {},
// onEvent = fn}; onEvent gets {id=, event="click"}. {bindings = {...}} alone updates the bindings
// of the existing layout entry. A Lua script is always one world's, so opts.world, when given,
// must be that world. Callbacks run only by the player's click (Runtime.RunSlot, in the scope of
// a typed line); entries go with the script that made them.

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/lang/slotspec"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// SlotEntry is one script's entry in a slot, as a front end draws it (the same JSON as the JS one).
type SlotEntry = slotspec.Entry

type slotRec struct {
	owner string
	p     *slotspec.Parsed
	fns   []*glua.LFunction // the callbacks, by the numbers in p.Cbs and p.OnEvent (1-based)
}

func slotKey(owner, world, slot, id string) string {
	return owner + "\x00" + world + "\x00" + slot + "\x00" + id
}

func (r *Runtime) slotFront() string {
	if r.opts.Front != "" {
		return r.opts.Front
	}
	return "gui"
}

// slotChanged tells the host that world's slots are another now: at once when the last notice is
// older than the window, else one notice at its end (the host reads the newest then).
func (r *Runtime) slotChanged(world string) {
	f := r.opts.OnSlots
	if f == nil || r.slotWait {
		return
	}
	now := r.clock.Now()
	wait := slotspec.NoticeEvery - now.Sub(r.slotLast)
	if wait <= 0 {
		r.slotLast = now
		f(world)
		return
	}
	r.slotWait = true
	gen := r.gen
	r.host.Schedule(wait, func() {
		r.slotWait = false
		if r.closed || r.gen != gen {
			return
		}
		r.slotLast = r.clock.Now()
		f(world)
	})
}

// dropSlots removes the entries of owner ("" every script's): they go with the script.
func (r *Runtime) dropSlots(owner string) {
	if len(r.slots) == 0 {
		return
	}
	worlds := map[string]bool{}
	for k, e := range r.slots {
		if owner == "" || e.owner == owner {
			worlds[e.p.View.World] = true
			delete(r.slots, k)
		}
	}
	for w := range worlds {
		r.slotChanged(w)
	}
}

// Slots lists the entries shown in the slots of world (this runtime's), by slot, order, package, id.
func (r *Runtime) Slots(world string) []SlotEntry {
	out := []SlotEntry{}
	for _, e := range r.slots {
		v := e.p.View
		if v.World == world && (v.Layout != nil || len(v.Items) > 0) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Slot != b.Slot {
			return a.Slot < b.Slot
		}
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.ID < b.ID
	})
	return out
}

// RunSlot runs the callback of a button the player clicked: item is a button's id (an entry of
// buttons) or a layout button's id (then the entry's onEvent gets {id, event="click"}). Only a
// front end calls it, on the loop, in the scope of a typed line. "no such button" when this
// runtime has no such entry (the front end then asks the JavaScript runtimes).
func (r *Runtime) RunSlot(world, pkg, slot, entry, item string) error {
	if r.closed {
		return ErrClosed
	}
	var rec *slotRec
	for _, e := range r.slots {
		v := e.p.View
		if v.World == world && v.Slot == slot && v.ID == entry && v.Package == pkg {
			rec = e
			break
		}
	}
	if rec == nil {
		return errors.New("no such button")
	}
	call := func(n int, args ...glua.LValue) error {
		if n < 1 || n > len(rec.fns) {
			return errors.New("no such button")
		}
		_, err := r.Call(CallHandler, rec.owner, world, rec.fns[n-1], args...)
		return err
	}
	if rec.p.View.Layout != nil {
		if !rec.p.Buttons[item] || rec.p.OnEvent == 0 {
			return errors.New("no such button")
		}
		ev := r.L.CreateTable(0, 2)
		ev.RawSetString("id", glua.LString(item))
		ev.RawSetString("event", glua.LString("click"))
		return call(rec.p.OnEvent, ev)
	}
	n, ok := rec.p.Cbs[item]
	if !ok {
		return errors.New("no such button")
	}
	for _, it := range rec.p.View.Items {
		if it.ID == item && it.Disabled {
			return errors.New("that button is disabled")
		}
	}
	return call(n)
}

// slotSpecJSON turns a Lua spec into the JSON the shared checks read: a function becomes
// {"$cb": n}, n its place in the returned list.
func slotSpecJSON(tb *glua.LTable) (json.RawMessage, []*glua.LFunction, error) {
	var fns []*glua.LFunction
	cb := func(v glua.LValue) (any, error) {
		f, ok := v.(*glua.LFunction)
		if !ok {
			return nil, errors.New("a function expected")
		}
		fns = append(fns, f)
		return map[string]any{"$cb": float64(len(fns))}, nil
	}
	m := map[string]any{}
	for _, k := range []string{"title", "order", "layout", "bindings", "variant", "caption", "fill", "wrap", "density", "height"} {
		v := tb.RawGetString(k)
		if v == glua.LNil {
			continue
		}
		x, err := fromLua(v)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %v", k, err)
		}
		m[k] = x
	}
	if v := tb.RawGetString("onEvent"); v != glua.LNil {
		x, err := cb(v)
		if err != nil {
			return nil, nil, errors.New("onEvent is a function")
		}
		m["onEvent"] = x
	}
	if v := tb.RawGetString("items"); v != glua.LNil {
		it, ok := v.(*glua.LTable)
		if !ok {
			return nil, nil, errors.New("items: a list of buttons expected")
		}
		items := []any{}
		for i := 1; i <= it.Len(); i++ {
			bt, ok := it.RawGetInt(i).(*glua.LTable)
			if !ok {
				return nil, nil, errors.New("a button is {id, label, run: function, hint?, icon?, primary?, disabled?, group?, role?, hue?, active?, menu?, fold?} or {id, kind: \"divider\"|\"spacer\"}")
			}
			b := map[string]any{}
			for _, k := range []string{"id", "label", "hint", "icon", "primary", "disabled", "kind", "group", "role", "hue", "active", "menu", "fold"} {
				if x := bt.RawGetString(k); x != glua.LNil {
					y, err := fromLua(x)
					if err != nil {
						return nil, nil, fmt.Errorf("button %s: %v", k, err)
					}
					b[k] = y
				}
			}
			if run := bt.RawGetString("run"); run != glua.LNil {
				x, err := cb(run)
				if err != nil {
					return nil, nil, errors.New("a button is {id, label, run: function, hint?, icon?, primary?, disabled?, group?, role?, hue?, active?, menu?, fold?} or {id, kind: \"divider\"|\"spacer\"}")
				}
				b["run"] = x
			}
			items = append(items, b)
		}
		m["items"] = items
	}
	raw, err := json.Marshal(m)
	return raw, fns, err
}

// slotAllowed checks the permission for slot: ui:slot, and for input.above ui:bar as well.
func (r *Runtime) slotAllowed(so *scriptEnv, slot string) error {
	p := gmcpkg.EnginePermission("ui:slot")
	if r.may(so, p) {
		return nil
	}
	if slot == slotspec.InputAbove && r.may(so, gmcpkg.EnginePermission("ui:bar")) {
		return nil
	}
	return r.refusal(so, p)
}

// slotWorld resolves the world a call is for: a script's own; opts.world naming another is refused.
func (r *Runtime) slotWorld(so *scriptEnv, slot string, opts glua.LValue) (string, error) {
	if err := r.slotAllowed(so, slot); err != nil {
		return "", err
	}
	if t, ok := opts.(*glua.LTable); ok {
		if w, ok := t.RawGetString("world").(glua.LString); ok && string(w) != "" && string(w) != r.cur.world {
			return "", fmt.Errorf("permission denied: a world package acts on its own world only")
		}
	} else if opts != glua.LNil && opts != nil {
		return "", errors.New("slot: options {world?} expected")
	}
	w := r.cur.world
	if w == "" || len(w) > 256 || strings.ContainsFunc(w, func(c rune) bool { return c < 32 || c == 127 }) {
		return "", errors.New("slot: a world name expected")
	}
	return w, nil
}

func (r *Runtime) slotSet(L *glua.LState, so *scriptEnv, slot string, id string, spec *glua.LTable, opts glua.LValue) int {
	fail := func(err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	if !r.cur.live {
		L.Push(glua.LFalse)
		return 1
	}
	w, err := r.slotWorld(so, slot, opts)
	if err != nil {
		return fail(err)
	}
	if err := slotspec.CheckName(r.slotFront(), slot); err != nil {
		return fail(err)
	}
	if !slotspec.ValidID(id) {
		return fail(errors.New("slot.set: (id, spec) expected; id: letters, digits . _ -, up to 64"))
	}
	k := slotKey(so.name, w, slot, id)
	prev, replace := r.slots[k]
	if !replace {
		n := 0
		for _, e := range r.slots {
			if e.owner == so.name && e.p.View.Slot == slot && e.p.View.World == w {
				n++
			}
		}
		if n >= slotspec.MaxSlotEntries {
			return fail(fmt.Errorf("slot.set: a package may own %d entries in a slot", slotspec.MaxSlotEntries))
		}
	}
	raw, fns, err := slotSpecJSON(spec)
	if err != nil {
		return fail(fmt.Errorf("slot.set: %v", err))
	}
	var pp *slotspec.Parsed
	if prev != nil {
		pp = prev.p
	}
	p, err := slotspec.Parse(strings.TrimPrefix(so.name, "pkg:"), w, slot, id, raw, pp)
	if err != nil {
		return fail(err)
	}
	rec := &slotRec{owner: so.name, p: p, fns: fns}
	if prev != nil && len(fns) == 0 && p.View.Layout != nil && prev.p.View.Layout != nil {
		rec.fns = prev.fns // a bindings-only update keeps the callbacks
	}
	if r.slots == nil {
		r.slots = map[string]*slotRec{}
	}
	r.slots[k] = rec
	r.slotChanged(w)
	L.Push(glua.LTrue)
	return 1
}

func (r *Runtime) slotRemove(L *glua.LState, so *scriptEnv, slot, id string, opts glua.LValue) int {
	if !r.cur.live {
		L.Push(glua.LFalse)
		return 1
	}
	w, err := r.slotWorld(so, slot, opts)
	if err != nil {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	k := slotKey(so.name, w, slot, id)
	if _, ok := r.slots[k]; !ok {
		L.Push(glua.LFalse)
		return 1
	}
	delete(r.slots, k)
	r.slotChanged(w)
	L.Push(glua.LTrue)
	return 1
}

func (r *Runtime) slotList(L *glua.LState, so *scriptEnv, slot string, opts glua.LValue) int {
	w, err := r.slotWorld(so, slot, opts)
	if err != nil {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	var l []SlotEntry
	for _, e := range r.slots {
		v := e.p.View
		if e.owner == so.name && v.World == w && (slot == "" || v.Slot == slot) {
			l = append(l, v)
		}
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].Slot != l[j].Slot {
			return l[i].Slot < l[j].Slot
		}
		return l[i].ID < l[j].ID
	})
	out := L.CreateTable(len(l), 0)
	for _, v := range l {
		b, _ := json.Marshal(v)
		var x any
		_ = json.Unmarshal(b, &x)
		out.Append(toLua(L, x))
	}
	L.Push(out)
	return 1
}

// slotTables returns wpmu.ui.slot and wpmu.ui.bar.
func (r *Runtime) slotTables(L *glua.LState, so *scriptEnv) (slot, bar *glua.LTable) {
	slot, bar = L.CreateTable(0, 4), L.CreateTable(0, 3)
	specArg := func(L *glua.LState, i int) *glua.LTable { return L.CheckTable(i) }
	slot.RawSetString("slots", L.NewFunction(func(L *glua.LState) int {
		out := L.CreateTable(0, 0)
		for _, s := range wm.SlotsOf(r.slotFront()) {
			out.Append(glua.LString(s))
		}
		L.Push(out)
		return 1
	}))
	slot.RawSetString("set", L.NewFunction(func(L *glua.LState) int {
		return r.slotSet(L, so, L.CheckString(1), L.CheckString(2), specArg(L, 3), L.Get(4))
	}))
	slot.RawSetString("remove", L.NewFunction(func(L *glua.LState) int {
		return r.slotRemove(L, so, L.CheckString(1), L.CheckString(2), L.Get(3))
	}))
	slot.RawSetString("list", L.NewFunction(func(L *glua.LState) int { return r.slotList(L, so, "", L.Get(1)) }))
	bar.RawSetString("set", L.NewFunction(func(L *glua.LState) int {
		return r.slotSet(L, so, slotspec.InputAbove, L.CheckString(1), specArg(L, 2), L.Get(3))
	}))
	bar.RawSetString("remove", L.NewFunction(func(L *glua.LState) int {
		return r.slotRemove(L, so, slotspec.InputAbove, L.CheckString(1), L.Get(2))
	}))
	bar.RawSetString("list", L.NewFunction(func(L *glua.LState) int { return r.slotList(L, so, slotspec.InputAbove, L.Get(1)) }))
	return slot, bar
}

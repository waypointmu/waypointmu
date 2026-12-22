// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"sort"

	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/slotspec"
)

// The shell's slots (wpmu.ui.slot and wpmu.ui.bar, lang/js/api_slot.go): the buttons and layouts
// packages put above and below the input line, in the status and top bars and in the corners of the
// game. The window gets them as the state event "slots" of the world's window session (the newest
// per session wins, so a tab opened later finds the current ones); a click comes back as an
// Activation on the pseudo tree slotTree.

// slotTree is the Activation.Tree of a click on a slot button; Value is {package, slot, entry, item}.
const slotTree = "wpmu-slot"

// SlotsView is the "slots" event's data: every entry of the world's slots.
type SlotsView struct {
	Session string         `json:"session"`
	Slots   []js.SlotEntry `json:"slots"`
}

// slotsChanged is js.Options.OnSlots: send the window the world's slots. On the loop.
func (e *Engine) slotsChanged(world string) {
	if e.sc == nil {
		return
	}
	win := e.attWin(world)
	entries := e.worldSlots(world)
	e.emitEvent(win, "slots:"+win, "slots", SlotsView{Session: win, Slots: entries})
	e.stateChanged("worlds")
	e.canvasFrames(world, entries) // surfaces.go: a canvas bound after its package presented
}

// worldSlots are the entries of world's slots: the JavaScript packages' and the Lua scripts'
// (wpmu.ui.slot in both languages), by slot, order, package, id.
func (e *Engine) worldSlots(world string) []js.SlotEntry {
	out := []js.SlotEntry{}
	if e.sc == nil {
		return out
	}
	if e.sc.rs != nil {
		out = append(out, e.sc.rs.Slots(world)...)
	}
	if e.sc.lua != nil {
		if rt, ok := e.sc.lua.Lookup(world); ok {
			for _, v := range rt.Slots(world) {
				out = append(out, jsSlotEntry(v))
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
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

func jsSlotNode(n *slotspec.Node) *js.SlotNode {
	if n == nil {
		return nil
	}
	o := &js.SlotNode{T: n.T, A: n.A, Text: n.Text}
	for i := range n.C {
		o.C = append(o.C, *jsSlotNode(&n.C[i]))
	}
	return o
}

// jsSlotEntry is a Lua script's entry in the shape the front end reads.
func jsSlotEntry(v slotspec.Entry) js.SlotEntry {
	o := js.SlotEntry{Package: v.Package, World: v.World, Slot: v.Slot, Target: "shell:" + v.Slot, ID: v.ID, Title: v.Title, Order: v.Order,
		Layout: jsSlotNode(v.Layout), Bindings: v.Bindings}
	for _, it := range v.Items {
		o.Items = append(o.Items, js.SlotItem{ID: it.ID, Label: it.Label, Hint: it.Hint, Icon: it.Icon, Primary: it.Primary, Disabled: it.Disabled})
	}
	return o
}

// Slots are the entries of the slots of the world a window session shows (also the "slots" event).
func (e *Engine) Slots(session string) []js.SlotEntry {
	out := []js.SlotEntry{}
	_ = e.Do(func() {
		out = e.worldSlots(e.attKey(session))
	})
	return out
}

// runSlot handles a click on a slot button: the player's own act, as a widget click is, so what
// the callback sends goes out from any display. On the loop.
func (e *Engine) runSlot(session string, v any) {
	m, ok := v.(map[string]any)
	if !ok || e.sc == nil {
		return
	}
	str := func(k string) string { s, _ := m[k].(string); return s }
	world := e.attKey(session)
	e.asPlayer(session, func() {
		var err error = errors.New("no such button")
		if e.sc.rs != nil {
			err = e.sc.rs.RunSlot(world, str("package"), str("slot"), str("entry"), str("item"))
		}
		if err != nil && e.sc.lua != nil { // not a JavaScript package's: a Lua script's
			if rt, ok := e.sc.lua.Lookup(world); ok {
				err = rt.RunSlot(world, str("package"), str("slot"), str("entry"), str("item"))
			}
		}
		if err != nil {
			e.jsLog("warn", "", err.Error())
		}
	})
}

// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"github.com/waypointmu/waypointmu/lang/js"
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
	if e.sc == nil || e.sc.rs == nil {
		return
	}
	win := e.attWin(world)
	entries := e.sc.rs.Slots(world)
	e.emitEvent(win, "slots:"+win, "slots", SlotsView{Session: win, Slots: entries})
	e.canvasFrames(world, entries) // surfaces.go: a canvas bound after its package presented
}

// Slots are the entries of the slots of the world a window session shows (also the "slots" event).
func (e *Engine) Slots(session string) []js.SlotEntry {
	out := []js.SlotEntry{}
	_ = e.Do(func() {
		if e.sc != nil && e.sc.rs != nil {
			out = e.sc.rs.Slots(e.attKey(session))
		}
	})
	return out
}

// runSlot handles a click on a slot button: the player's own act, as a widget click is, so what
// the callback sends goes out from any display. On the loop.
func (e *Engine) runSlot(session string, v any) {
	m, ok := v.(map[string]any)
	if !ok || e.sc == nil || e.sc.rs == nil {
		return
	}
	str := func(k string) string { s, _ := m[k].(string); return s }
	world := e.attKey(session)
	e.asPlayer(session, func() {
		if err := e.sc.rs.RunSlot(world, str("package"), str("slot"), str("entry"), str("item")); err != nil {
			e.jsLog("warn", "", err.Error())
		}
	})
}

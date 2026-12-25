// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
)

// tfvars.go: the TinyFugue variables that change how the window shows output. The window applies
// them (src/lib/tfvars.ts): wrap, wrapsize, wrapspace and wrappunct shape long lines, visual the
// status bar, keyboard_style and keyboard_profile the input line's keys (src/lib/keyboardStyle.ts), and more is the pager (output stops after a screenful until the player pages on).
// The interpreter reports a change of one of its variables when the engine polls (afterTask), the
// engine sends it as a "tfvar" event, and a window that attaches later is given the current values
// with its snapshot.

// windowTFVars are the variables the window follows.
var windowTFVars = map[string]bool{
	"wrap": true, "wrapsize": true, "wrapspace": true, "wrappunct": true, "visual": true, "more": true,
	// the keyboard style the player set (/keyboard, /set keyboard_style) and the one cairn-tf's keyboard file applied
	"keyboard_style": true, "keyboard_profile": true,
}

// watchTFVars starts forwarding changes of the window's variables. What the engine itself set
// before this is the starting point, not a change.
func (e *Engine) watchTFVars() {
	e.in.WatchVar("keyboard_style") // not among the variables the interpreter follows by itself
	e.in.WatchVar("keyboard_profile")
	e.in.WatchVar("emulation") // the width the game is told follows it too (NAWSWidth)
	e.in.PollVars()
	e.refreshNAWS(false)
	e.in.OnVarChange(func(name, old, value string) {
		e.varBus.publishGlobal(name, old, value) // every subscriber, whatever the variable (vardata.go)
		if name == "wrap" || name == "wrapsize" {
			for _, s := range e.order { // the game is told the new width at once (TinyFugue's ch_wrap)
				s.retell()
			}
		}
		if name == "wrap" || name == "wrapsize" || name == "emulation" {
			e.refreshNAWS(true)
		}
		if !windowTFVars[name] {
			return
		}
		if e.tfvars == nil {
			e.tfvars = map[string]string{}
		}
		e.tfvars[name] = value
		e.emitEvent("", "tfvar:"+name, "tfvar", map[string]string{"name": name, "value": value})
	})
}

// tfvarMessages are the values of the window's variables that have been changed, as snapshot
// messages for a window that attaches after them.
func (e *Engine) tfvarMessages() []head.Message {
	var out []head.Message
	for name, value := range e.tfvars {
		out = append(out, head.Message{Class: head.State, Key: "tfvar:" + name,
			Payload: gui.Event{Name: "tfvar", Data: map[string]string{"name": name, "value": value}}})
	}
	return out
}

// TFVars is the window's TinyFugue variables that have changed since start, for a window that
// loads after the engine began (a startup file may have set them before there was a window to
// hear it). The window applies them once and then follows the "tfvar" events.
func (e *Engine) TFVars() map[string]string {
	out := map[string]string{}
	_ = e.Do(func() {
		for k, v := range e.tfvars {
			out[k] = v
		}
	})
	return out
}

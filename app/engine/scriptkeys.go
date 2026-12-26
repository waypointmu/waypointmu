// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/keys"
)

// scriptkeys.go: the key chords scripts bound with wpmu.keys. A key handler in the window cannot
// wait for the engine, so the window keeps each session's chords (ScriptKeys, and the
// "scriptkeys" event that updates it) and gives a bound press to ScriptKey instead of the input
// line.

// ScriptKeysEvent is the "scriptkeys" event: the chords scripts take in a session's tab changed.
type ScriptKeysEvent struct {
	Session string   `json:"session"`
	Chords  []string `json:"chords"` // as keys.Canonical spells them
}

// ScriptKeys lists the chords a press in the session's tab ("" is the console) would reach.
func (e *Engine) ScriptKeys(session string) []string {
	out := []string{}
	_ = e.Do(func() {
		if e.sc != nil {
			out = e.scriptChords(e.attKey(session))
		}
	})
	return out
}

// ScriptKey runs the script binding of a chord pressed in the session's tab, and reports whether
// one took it; when none did the window handles the key as usual.
func (e *Engine) ScriptKey(session, chord string) bool {
	took := false
	_ = e.Do(func() {
		if e.sc != nil {
			world := e.attKey(session)
			if c, err := keys.Canonical(chord); err == nil && slices.Contains(e.scriptChords(world), c) {
				took = e.sc.keys.DispatchIn(world, c)
			}
		}
	})
	return took
}

// scriptKeysChanged tells the window the chords of every tab where they changed. Loop-owned.
func (e *Engine) scriptKeysChanged() {
	if e.sc == nil {
		return
	}
	tabs := map[string]string{"": ""} // the tab's id -> its world
	for id := range e.sessions {
		tabs[id] = id
	}
	for key := range e.att.worlds {
		tabs[e.attWin(key)] = key
	}
	for tab, world := range tabs {
		chords := e.scriptChords(world)
		sig := strings.Join(chords, " ")
		if e.sc.keysSent[tab] == sig {
			continue
		}
		e.sc.keysSent[tab] = sig
		e.emitEvent(tab, "scriptkeys:"+tab, "scriptkeys", ScriptKeysEvent{Session: tab, Chords: slices.Clone(chords)})
	}
}

// scriptChords is the chords script bindings take in world: those bound, less the keys TinyFugue
// does something with (the player's bindings and the stock ones stay first). Loop-owned.
func (e *Engine) scriptChords(world string) []string {
	chords := e.sc.keys.Chords(world)
	if len(chords) == 0 {
		return chords
	}
	for _, b := range e.in.Bindings() {
		defined := func(name string) bool { return e.in.FindMacro(name) != nil }
		if c, ok := keys.FromTerminal(b.Seq); ok && keys.TFTakes(b.Macro.Body, b.Macro.Invisible, defined) {
			chords = slices.DeleteFunc(chords, func(x string) bool { return x == c })
		}
	}
	return chords
}

// keyCommand runs a binding made with a command string: the command goes to the world as a
// widget's button does, through the script aliases. "" is the world in front.
func (e *Engine) keyCommand(world, _, text string) error {
	if world == "" {
		world = e.ForegroundWorld()
	}
	if world == "" {
		return errors.New("no world to send to")
	}
	e.runWidgetCommand(world, text)
	return nil
}

// Keys and KeyCommand implement lang/lua.KeysHost.
func (h luaHost) Keys() *keys.Registry { return h.e.scr().keys }

func (h luaHost) KeyCommand(world, owner, text string) error {
	return h.e.keyCommand(world, owner, text)
}

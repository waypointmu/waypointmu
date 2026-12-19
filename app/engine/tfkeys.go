// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"time"
)

// tfkeys.go: the key sequences TinyFugue scripts have bound (/bind, /def -b, /load of a kb-*.tf
// file). The window passes a key to the engine only if it is in that set (it pulls the set once, at
// mount: KeyBindings), so a key bound later does nothing until the window hears of it: the engine
// sends a "tfkeys" event when the set changes. The interpreter has no notice of a binding change,
// so the engine compares the set after work, at most every tfkeysEvery, and once more after a
// pause, so the last change is not missed.

const tfkeysEvery = 400 * time.Millisecond

// pollTFKeys sends "tfkeys" when the set of bound keys has changed. Loop-owned.
func (e *Engine) pollTFKeys() {
	now := e.o.Now()
	if now.Sub(e.tfkeysAt) < tfkeysEvery {
		if !e.tfkeysArmed {
			e.tfkeysArmed = true
			e.loop.After(tfkeysEvery, func() {
				e.tfkeysArmed = false
				e.pollTFKeys()
			})
		}
		return
	}
	e.tfkeysAt = now
	var seqs []string
	for _, b := range e.in.Bindings() {
		seqs = append(seqs, b.Seq)
	}
	sig := strings.Join(seqs, "\x00")
	if e.tfkeysSent && sig == e.tfkeysSig {
		return
	}
	e.tfkeysSent, e.tfkeysSig = true, sig
	if seqs == nil {
		seqs = []string{}
	}
	e.emitEvent("", "tfkeys", "tfkeys", map[string]any{"seqs": seqs})
}

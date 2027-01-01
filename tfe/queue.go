// SPDX-License-Identifier: GPL-3.0-or-later

package tfe

import (
	"strings"

	"github.com/waypointmu/gtfparser2/v2/engine"
)

// queue runs work through the engine's queue, the only way a script may /await. It reports false
// when the caller must make the engine's direct call instead: inside a running script, where the
// caller needs the result now.
func (in *Interp) queue(w engine.Work) (o engine.Outcome, ran bool) {
	// While the debugger holds a run everything queued waits behind it, so its own command is run
	// directly: otherwise "/devtools cont", typed, could never arrive.
	if in.busy > 0 || w.Input != nil && strings.HasPrefix(w.Input.Text, "/devtools") && in.paused() {
		return o, false
	}
	w.Done = func(got engine.Outcome) { o = got }
	if _, err := in.e.Submit(w); err != nil {
		in.Warnf("%v", err)
		return o, true
	}
	defer in.enter()()
	in.pump()
	return o, true
}

// pump runs what waits. A run the debugger stops stays paused until Pump is called again after
// its Resume.
func (in *Interp) pump() {
	st := in.e.Pump(engine.Slice{})
	for st == engine.PumpMore {
		st = in.e.Pump(engine.Slice{})
	}
	if st == engine.PumpPaused && in.onPause != nil {
		in.onPause()
	}
}

// Pump goes on with what waits, after the debugger's Resume or Abort.
func (in *Interp) Pump() {
	if in.busy > 0 {
		// Resumed by a command of its own (/devtools cont): the held run goes on after it.
		in.after = append(in.after, in.Pump)
		return
	}
	defer in.enter()()
	in.pump()
	in.skipLine = false
}

// SetPauseHook is told, after the run has stopped, that the debugger holds one. A host call.
func (in *Interp) SetPauseHook(f func()) { in.onPause = f }

// paused reports a run held by the debugger.
func (in *Interp) paused() bool {
	d := in.e.Debugger()
	return d != nil && d.Paused()
}

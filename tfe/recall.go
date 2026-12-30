// SPDX-License-Identifier: GPL-3.0-or-later

package tfe

import "strings"

// recallState is where the player is in the input history: back counts entries from the newest,
// 0 being the line that was being written, which is kept while older ones are shown.
type recallState struct {
	back     int
	draft    string
	scripted bool // the draft held a script's text
	shown    string
}

// recall is tf's /dokey recallb, recallf, recallbeg, recallend, searchb and searchf: the engine
// leaves them to whoever owns the input line. It reports 1 when the line changed.
func (in *Interp) recall(key string, n int) int {
	h := in.InputHistory()
	r := &in.recalling
	if r.back == 0 || r.back > len(h) || in.input.text != r.shown {
		// not recalling, or the line was edited since: it is the draft now
		if r.back == 0 || in.input.text != r.shown {
			*r = recallState{draft: in.input.text, scripted: in.scripted}
		}
	}
	back := r.back
	prefix := r.draft
	switch key {
	case "RECALLB":
		back = min(back+n, len(h))
	case "RECALLF":
		back = max(back-n, 0)
	case "RECALLBEG":
		back = len(h)
	case "RECALLEND":
		back = 0
	case "SEARCHB":
		for i := back + 1; i <= len(h) && n > 0; i++ {
			if strings.HasPrefix(h[len(h)-i], prefix) {
				back, n = i, n-1
			}
		}
	case "SEARCHF":
		for i := back - 1; i >= 0 && n > 0; i-- {
			if i == 0 || strings.HasPrefix(h[len(h)-i], prefix) {
				back, n = i, n-1
			}
		}
	}
	if back == r.back {
		return 0
	}
	r.back = back
	if back == 0 {
		r.shown, in.scripted = r.draft, r.scripted
	} else {
		r.shown = h[len(h)-back]
		// A key that brings back a line the player typed earlier leaves it theirs.
		in.scripted = !(in.inKey && in.typedBefore(r.shown))
	}
	in.input.Set(r.shown, len(r.shown))
	return 1
}

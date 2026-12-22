// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/net/telnet"
)

// What this client itself receives of a world a relay holds (lines, prompts, GMCP, MSDP, session
// states) is recorded as frames labelled with the relay (Frame.Via): "seen by this client". The raw
// telnet bytes stay on the relay; its own DevTools has them (devtools_remote). Volume is capped.
const (
	relayFramesPerSec = 300  // frames a world's stream records in one second; more are counted and said
	relayTextMax      = 4096 // bytes of a line or a payload kept
)

// RelayTap records one relay world's stream as seen by this client.
type RelayTap struct {
	h       *Hub
	session string
	via     string

	mu      sync.Mutex
	started time.Time
	n       int
	skipped int
}

// Relay returns a tap recording what this client sees of a relay's world, under the session name
// the window uses for it (its tab). Frames only count while a view is attached or recording is on.
func (h *Hub) Relay(session, via string) *RelayTap {
	return &RelayTap{h: h, session: session, via: via}
}

func clip(s string) string {
	if len(s) <= relayTextMax {
		return strings.ToValidUTF8(s, string(utf8.RuneError))
	}
	s = s[:relayTextMax]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s + "…"
}

func (t *RelayTap) emit(f Frame) {
	if !t.h.Active() {
		return
	}
	now := t.h.now()
	t.mu.Lock()
	if now-t.started.UnixMilli() >= 1000 {
		t.started, t.n = time.UnixMilli(now), 0
	}
	t.n++
	over := t.n > relayFramesPerSec
	var pending []Frame
	if over {
		t.skipped++
	} else if t.skipped > 0 {
		pending = append(pending, Frame{Kind: KindNote, Via: t.via, Text: itoa(t.skipped) + " frames not recorded (too many at once)"})
		t.skipped = 0
	}
	t.mu.Unlock()
	if over {
		return
	}
	f.Via = t.via
	t.record(append(pending, f))
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (t *RelayTap) record(fs []Frame) {
	now := t.h.now()
	for i := range fs {
		fs[i].T, fs[i].Session, fs[i].Dir, fs[i].Via = now, t.session, "in", t.via
	}
	h := t.h
	h.mu.Lock()
	msgs := h.addFrames(fs)
	views := h.viewList()
	h.mu.Unlock()
	h.deliver(views, msgs)
}

// Note records a state of the session (connected, ended) in the timeline.
func (t *RelayTap) Note(text string) {
	t.emit(Frame{Kind: KindNote, Text: clip(text)})
}

// Line records a game line or prompt as the relay delivered it.
func (t *RelayTap) Line(text string, prompt bool) {
	if prompt {
		text = "(prompt) " + text
	}
	text = clip(text)
	t.emit(Frame{Kind: KindText, Text: text, Raw: []byte(text)})
}

// GMCP records a GMCP message: its package and decoded payload.
func (t *RelayTap) GMCP(pkg string, data []byte) {
	f := Frame{Kind: KindSB, Opt: int(telnet.OptGMCP), OptName: OptionName(telnet.OptGMCP), Proto: "gmcp", Name: pkg}
	body := strings.TrimSpace(string(data))
	if body != "" {
		var v any
		if json.Unmarshal([]byte(body), &v) == nil {
			if nv, changed := redactValue(v); changed {
				v, f.Redacted = nv, true
			}
			f.Value = v
			if b, err := json.Marshal(v); err == nil {
				body = string(b)
			}
		} else if strings.Contains(strings.ToLower(body), "pass") {
			f.Text, f.Redacted = Hidden, true
			body = Hidden
		} else {
			f.Text = clip(body)
		}
	}
	f.Raw = []byte(clip(pkg + " " + body))
	t.emit(f)
}

// MSDP records an MSDP message: its variables.
func (t *RelayTap) MSDP(vars map[string]any) {
	var v any = vars
	f := Frame{Kind: KindSB, Opt: int(telnet.OptMSDP), OptName: OptionName(telnet.OptMSDP), Proto: "msdp"}
	if nv, changed := redactValue(v); changed {
		v, f.Redacted = nv, true
	}
	f.Value = v
	t.emit(f)
}

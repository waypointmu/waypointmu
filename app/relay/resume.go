// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package relay

// Taking a game up from where it was left. A dial says resume=1; a relay that knows it marks what
// it sends again or kept back with "replay" frames, and says where the stream stands (wpmu
// internal/relay/resume.go). This side counts on from there, exactly as the relay counts, and tells
// the engine the position it can ask from next time. A relay that does not know resume sends no
// frames: nothing is marked and no position is told.

import gnet "github.com/waypointmu/waypointmu/net"

// tally counts a game's plain telnet stream as the relay does: the bytes of text without telnet
// commands, and the GMCP and MSDP messages and GA/EOR marks. safeOff and safeOOB are the newest
// place the stream can be taken up from: the end of a line, or a message between lines.
type tally struct {
	state   int
	opt     byte
	sublen  int
	partial bool // text of a line that has not ended

	off, oob         int64
	safeOff, safeOOB int64
}

const (
	tData = iota
	tIAC
	tOption
	tSub
	tSubIAC
)

func (t *tally) feed(p []byte) {
	for _, c := range p {
		switch t.state {
		case tData:
			if c == 255 {
				t.state = tIAC
				continue
			}
			t.off++
			t.partial = c != '\n'
			if !t.partial {
				t.safe()
			}
		case tIAC:
			t.state = tData
			switch {
			case c == 255:
				t.off += 2
				t.partial = true
			case c == 250:
				t.state, t.opt, t.sublen = tSub, 0, 0
			case c >= 251 && c <= 254:
				t.state = tOption
			case c == 249 || c == 239: // GA, EOR: a prompt ends
				t.oob++
				t.partial = false
				t.safe()
			}
		case tOption:
			t.state = tData
		case tSub:
			if t.sublen == 0 {
				t.opt = c
			}
			t.sublen++
			if c == 255 {
				t.state = tSubIAC
			}
		case tSubIAC:
			if c != 240 {
				t.sublen++
				t.state = tSub
				continue
			}
			t.state = tData
			if t.sublen > 1 && (t.opt == 201 || t.opt == 69) {
				t.oob++
			}
			if !t.partial {
				t.safe()
			}
		}
	}
}

func (t *tally) safe() { t.safeOff, t.safeOOB = t.off, t.oob }

// replayMark is a "replay" frame of the relay.
type replayMark struct {
	Kind  string `json:"kind"`
	Bytes int    `json:"bytes"`
	From  int64  `json:"from"`
	To    int64  `json:"to"`
	OOB   int64  `json:"oob"`
	Gap   bool   `json:"gap"`
}

// marks is a connection's account of what its stream is (read side only).
type marks struct {
	session string // the relay's id of the game
	tally   tally
	counted bool // the relay said where the stream stands: positions are told
	left    int  // bytes of a replay still to come
	state   bool // that replay is remembered state
	end     replayMark
	told    gnet.Position

	now gnet.Mark // what the last Read returned
}

// begin takes a "replay" frame. It reports whether there is something to tell at once.
func (m *marks) begin(f replayMark) bool {
	m.state = f.Kind == "state"
	m.left = f.Bytes
	if m.state {
		return false
	}
	if f.To < 0 {
		m.counted = false
		m.now.Gap = f.Gap
		return f.Gap
	}
	m.counted, m.end = true, f
	from := f.From
	if f.Bytes == 0 {
		from = f.To
	}
	m.tally = tally{off: from, safeOff: from}
	m.now.Gap = f.Gap
	if f.Bytes == 0 {
		m.finish()
		m.note(false)
		return true
	}
	return f.Gap
}

// take counts bytes about to be given to the reader, replayed or live.
func (m *marks) take(p []byte) {
	replay := m.left > 0
	state := replay && m.state
	if replay {
		m.left -= len(p)
	}
	if !state {
		m.tally.feed(p)
		if replay && m.left <= 0 {
			m.finish()
		}
	}
	m.note(replay)
	m.now.State, m.now.Done = state, replay && m.left <= 0
}

// finish ends a history replay: the relay's count of messages is the one to go on from.
func (m *marks) finish() {
	d := m.end.OOB - m.tally.oob
	m.tally.oob, m.tally.safeOOB = m.end.OOB, m.tally.safeOOB+d
	m.tally.off = m.end.To
}

// note sets what Mark says about what was just read.
func (m *marks) note(replay bool) {
	m.now.Replay, m.now.State, m.now.Pos, m.now.Done = replay, false, nil, false
	if !m.counted || m.session == "" || replay && m.left > 0 {
		return
	}
	p := gnet.Position{Session: m.session, Off: m.tally.safeOff, OOB: max(m.tally.safeOOB, 0)}
	if p != m.told {
		m.told = p
		m.now.Pos = &p
	}
}

// Mark implements net.Marker.
func (x *conn) Mark() gnet.Mark {
	out := x.m.now
	x.m.now.Gap, x.m.now.Pos = false, nil
	return out
}

var _ gnet.Marker = (*conn)(nil)

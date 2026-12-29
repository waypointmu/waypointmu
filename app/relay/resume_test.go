// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package relay

import "testing"

func TestTallyCountsAsTheRelayDoes(t *testing.T) {
	var ta tally
	// IAC WILL GMCP, a line, a GMCP message, half a line, IAC IAC, GA
	for _, b := range [][]byte{{255, 251, 201}, []byte("hi\r\n"), {255, 250, 201}, []byte("Room.Info {}"), {255, 240}, []byte("ab")} {
		ta.feed(b)
	}
	if ta.off != 6 || ta.oob != 1 || ta.safeOff != 4 || ta.safeOOB != 1 {
		t.Fatalf("%+v", ta)
	}
	for _, c := range []byte{255, 255, 255, 249} { // byte by byte
		ta.feed([]byte{c})
	}
	if ta.off != 8 || ta.oob != 2 || ta.safeOff != 8 {
		t.Fatalf("after a prompt: %+v", ta)
	}
}

func TestMarksOfAHistoryReplay(t *testing.T) {
	m := marks{session: "s1"}
	if m.begin(replayMark{Kind: "history", Bytes: 8, From: 100, To: 108, OOB: 3}) {
		t.Fatal("nothing to tell yet")
	}
	m.take([]byte("one\r\n"))
	if !m.now.Replay || m.now.Done || m.now.Pos != nil {
		t.Fatalf("part of a replay: %+v", m.now)
	}
	m.take([]byte("ab\n"))
	if !m.now.Replay || !m.now.Done || m.now.Pos == nil || m.now.Pos.Off != 108 || m.now.Pos.OOB != 3 {
		t.Fatalf("its end: %+v %+v", m.now, m.now.Pos)
	}
	m.take([]byte("live\r\n"))
	if m.now.Replay || m.now.Pos == nil || m.now.Pos.Off != 114 {
		t.Fatalf("live after it: %+v %+v", m.now, m.now.Pos)
	}
}

func TestMarksOfAStateReplayDoNotMoveThePosition(t *testing.T) {
	m := marks{session: "s1"}
	m.begin(replayMark{Kind: "history", To: 50, OOB: 2, Gap: true})
	if !m.now.Gap {
		t.Fatal("the gap is not told")
	}
	x := &conn{m: m}
	x.Mark()
	x.m.begin(replayMark{Kind: "state", Bytes: 6})
	x.m.take([]byte{255, 250, 201, 'x', 255, 240})
	if !x.m.now.Replay || !x.m.now.State || !x.m.now.Done || x.m.tally.off != 50 || x.m.tally.oob != 2 {
		t.Fatalf("%+v %+v", x.m.now, x.m.tally)
	}
}

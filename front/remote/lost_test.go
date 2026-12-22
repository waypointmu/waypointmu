// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package remote

import (
	"testing"

	"github.com/coder/websocket"
	"github.com/waypointmu/waypointmu/swp/proto"
)

func (r *recorder) losts() []Lost {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Lost
	for _, m := range r.got {
		if p, ok := m.Payload.(Lost); ok && m.Key == KeyLost {
			out = append(out, p)
		}
	}
	return out
}

// The relay's lost frame reaches the head once; the 4410 close after it adds nothing, and a bare 4410 close says it for every session.
func TestLostFrameAndClose(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	r.e.line("w", "before", proto.KindGame)
	rec := &recorder{}
	l := r.link(t, rec, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "backlog", func() bool { return len(rec.lineSeqs("w")) == 1 })

	l.noteLost("w", []byte(`{"type":"lost","id":"w","start":0,"end":5}`))
	l.noteLost("w", nil) // the close that follows
	got := rec.losts()
	if len(got) != 1 || got[0].Session != "w" || len(got[0].Frame) == 0 {
		t.Fatalf("frame then close: %+v", got)
	}

	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	l.lost(c, websocket.CloseError{Code: 4410, Reason: "lost"})
	got = rec.losts()
	if len(got) != 2 || got[1].Session != "w" || got[1].Frame != nil {
		t.Fatalf("bare close: %+v", got)
	}
	if l.Info().State != StateUnreachable {
		t.Fatalf("%+v", l.Info())
	}
}

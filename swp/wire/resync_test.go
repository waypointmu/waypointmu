// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import (
	"context"
	"log/slog"
	"testing"
)

func resyncClient(n int) *client {
	ctx, stop := context.WithCancel(context.Background())
	s := &Server{log: slog.New(slog.NewTextHandler(discard{}, nil))}
	return &client{s: s, ctx: ctx, stop: stop, out: make(chan []byte, n)}
}

func drainOut(c *client) []string {
	var out []string
	for {
		select {
		case b := <-c.out:
			out = append(out, string(b))
		default:
			return out
		}
	}
}

// An armed peer that overflows gets the resync frame alone and nothing after it until EndResync.
func TestOverflowResyncsArmedPeer(t *testing.T) {
	c := resyncClient(3)
	c.ArmResync([]byte("R"))
	for _, f := range []string{"a", "b", "c"} {
		if !c.SendRaw([]byte(f)) {
			t.Fatal("dropped before full")
		}
	}
	if c.SendRaw([]byte("d")) {
		t.Fatal("overflowing frame reported queued")
	}
	if !c.Resyncing() {
		t.Fatal("not resyncing")
	}
	if c.SendRaw([]byte("e")) {
		t.Fatal("a frame was queued while resyncing")
	}
	if got := drainOut(c); len(got) != 1 || got[0] != "R" {
		t.Fatalf("queue after overflow = %q, want only the resync frame", got)
	}
	c.mu.Lock()
	dropped := c.dropped
	c.mu.Unlock()
	if dropped {
		t.Fatal("an armed peer was dropped")
	}
	c.EndResync()
	if !c.SendRaw([]byte("f")) {
		t.Fatal("frame dropped after EndResync")
	}
	if got := drainOut(c); len(got) != 1 || got[0] != "f" {
		t.Fatalf("after EndResync = %q", got)
	}
}

// A peer that is not armed is dropped on overflow, as plain SWP always did.
func TestOverflowDropsPlainPeer(t *testing.T) {
	c := resyncClient(1)
	c.carried = true // Close says nothing on the (absent) connection
	c.SendRaw([]byte("a"))
	if c.SendRaw([]byte("b")) {
		t.Fatal("queued past the limit")
	}
	c.mu.Lock()
	dropped := c.dropped
	c.mu.Unlock()
	if !dropped {
		t.Fatal("plain peer not dropped")
	}
}

// The writer takes frames out of the queue while an overflow drains it; a frame it took after the
// drain began must not be written (the frames before it were thrown away: the peer would hold a
// line past a hole), but the resync frame, and everything after EndResync, must.
func TestWriterDiscardsFramesTakenDuringResync(t *testing.T) {
	c := resyncClient(3)
	c.ArmResync([]byte("R"))
	if c.staleFrame([]byte("a")) {
		t.Fatal("a frame was stale before any overflow")
	}
	for _, f := range []string{"a", "b", "c"} {
		c.SendRaw([]byte(f))
	}
	c.SendRaw([]byte("d")) // overflow: resyncing
	if !c.staleFrame([]byte("b")) {
		t.Fatal("a frame queued before the overflow was not stale during the resync")
	}
	if c.staleFrame([]byte("R")) {
		t.Fatal("the resync frame was stale")
	}
	c.EndResync()
	if c.staleFrame([]byte("b")) {
		t.Fatal("a frame was stale after EndResync")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import "bytes"

// Resync instead of drop (docs/design/05-forwarding.md, "How a slow head is handled"). A plain SWP
// peer whose outbound queue fills is dropped, as always. A peer whose backend armed resync (an
// ext.head peer: it understands head.resync) is instead made whole again:
//
//  1. The queue is full: everything queued is thrown away, the peer is marked resyncing and the
//     backend's resync frame (head.resync) is queued alone.
//  2. While resyncing every other frame for the peer is dropped, so no live entry can arrive
//     after the resync frame and move the peer's de-duplication floor past what it lost.
//  3. The peer answers (head.resynced); the backend detaches it from its sessions, calls
//     EndResync, and the peer re-attaches each session from the last seq it holds: the replay
//     comes from the ring with the usual attach seam.

// A fourth rule keeps the frames the peer does see a prefix of what was sent: startResyncLocked
// empties the queue while the writer goroutine may be taking frames out of it too, so the writer
// could write a frame the drain skipped, after frames the drain threw away. The peer would then
// hold a line past a hole, and re-attaching from it would never replay the hole. The writer asks
// staleFrame for every frame it takes out of the queue and discards what it says is stale.

// Resyncable is implemented by the server's peers.
type Resyncable interface {
	// ArmResync makes an outbound overflow send frame instead of dropping the peer. nil disarms.
	ArmResync(frame []byte)
	// Resyncing reports whether the peer overflowed and has not been ended with EndResync.
	Resyncing() bool
	// EndResync lets frames through again (after the peer answered the resync frame).
	EndResync()
}

func (c *client) ArmResync(frame []byte) {
	c.rmu.Lock()
	c.resyncFrame = frame
	c.rmu.Unlock()
}

func (c *client) Resyncing() bool {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.resyncing
}

func (c *client) EndResync() {
	c.rmu.Lock()
	c.resyncing = false
	c.rmu.Unlock()
}

// staleFrame reports whether b, just taken out of the queue by the writer, must not be written:
// the peer is resyncing and b is not the resync frame, so b was queued before the overflow and
// either the drain has thrown away the frames ahead of it or is about to.
func (c *client) staleFrame(b []byte) bool {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.resyncing && !bytes.Equal(b, c.resyncFrame)
}

// startResyncLocked handles a full queue for an armed peer. c.rmu held.
func (c *client) startResyncLocked() {
	c.resyncing = true
	for drained := false; !drained; {
		select {
		case <-c.out:
		default:
			drained = true
		}
	}
	c.out <- c.resyncFrame // the queue is empty and every sender holds rmu: this cannot block
	c.s.log.Info("wire: client overflowed, resyncing", "device", c.devID)
}

var _ Resyncable = (*client)(nil)

// flushQueued writes what is queued, as the writer does at the start of a handover. A frame taken
// while the peer is resyncing is stale (see staleFrame) and is discarded. It reports false when
// a write failed.
func (c *client) flushQueued(write func([]byte) bool) bool {
	for {
		select {
		case b := <-c.out:
			if c.staleFrame(b) {
				continue
			}
			if !write(b) {
				return false
			}
		default:
			return true
		}
	}
}

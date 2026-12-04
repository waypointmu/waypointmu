// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"encoding/binary"
	"time"
)

// Replays: a recorded session is a run of records, each the delay before it (milliseconds), the
// number of bytes and the bytes the game sent, as Mudlet writes its .dat replays (QDataStream,
// big-endian: a 4-byte signed delay, or an 8-byte one in the shape Mudlet wrote for a while, then
// a 4-byte signed length). Playing one feeds each record's bytes through the session's normal
// line path (Session feed: telnet, charset, lines, triggers) after its delay.

// ReplayMaxChunk is the largest record a replay may hold (Mudlet's BUFFER_SIZE).
const ReplayMaxChunk = 100000

// ReplayChunk is one record.
type ReplayChunk struct {
	Delay time.Duration
	Data  []byte
	Next  int // the offset of the next record
}

// CheckReplay reports whether data is a replay, and in which shape (wide: 8-byte delays). Every
// record must read whole with a delay and a length that are not negative and a length within
// ReplayMaxChunk; a file of nothing but empty records (a zeroed file) is no replay.
func CheckReplay(data []byte) (ok, wide bool) {
	for _, w := range []bool{false, true} {
		chunks, bytes, good := 0, 0, true
		for off := 0; good && off < len(data); {
			c, err := ReadReplayChunk(data, off, w)
			if err {
				good = false
				break
			}
			chunks++
			bytes += len(c.Data)
			off = c.Next
		}
		if good && !(chunks > 0 && bytes == 0) {
			return true, w
		}
		if good {
			return false, false
		}
	}
	return false, false
}

// ReadReplayChunk reads the record at off; bad is true when its header cannot be read or is out
// of range. A record whose bytes run past the end gives what there is.
func ReadReplayChunk(data []byte, off int, wide bool) (c ReplayChunk, bad bool) {
	var delay int64
	if wide {
		if off+8 > len(data) {
			return c, true
		}
		delay = int64(binary.BigEndian.Uint64(data[off:]))
		off += 8
		if delay > 1<<31-1 {
			return c, true
		}
	} else {
		if off+4 > len(data) {
			return c, true
		}
		delay = int64(int32(binary.BigEndian.Uint32(data[off:])))
		off += 4
	}
	if off+4 > len(data) {
		return c, true
	}
	n := int(int32(binary.BigEndian.Uint32(data[off:])))
	off += 4
	if delay < 0 || n < 0 || n > ReplayMaxChunk {
		return c, true
	}
	end := min(off+n, len(data))
	return ReplayChunk{Delay: time.Duration(delay) * time.Millisecond, Data: data[off:end], Next: end}, false
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

// Feature "zlink": optional compression of the relay <-> client link (SWP over WebSocket). It is
// transport only: MCCP from a game is always decompressed at the holder, and every history seq,
// backlog and resume position counts the uncompressed game bytes, never these frames.
//
// Scheme (the simplest sound one): per-message, independent raw DEFLATE (compress/flate). A frame
// that is worth compressing goes out as a WebSocket BINARY message: one marker byte (zlinkMark) and
// the DEFLATE stream of the very JSON text the plain frame would have carried. Everything else stays
// a plain TEXT message, byte for byte as before: the handshake (hello, challenge, welcome), anything
// shorter than zlinkMinBytes, and any frame that does not shrink. Each message is self-contained (no
// shared window), so a lost or reordered frame, a resume after a reconnect, or a replayed backlog
// can never leave the two ends out of step; the price is a lower ratio on small frames, which the
// size threshold keeps from mattering. (Contextual takeover would do better on a long stream but ties
// the decoder to every earlier frame; a restart carry of the socket would have to export the window.)
//
// Negotiation is the one of "ids" and "notices": the holder announces "zlink" in welcome.features
// (ServerConfig.Zlink), a client opts in by offering it in hello.offer (ClientOptions.Zlink), and the
// holder answers it in welcome.negotiated. Only after both are in the welcome do binary frames
// exist, so a peer that did not offer or did not agree sees nothing different.
//
// Receivers are hostile-input safe: the inflated size is capped at the frame limit of the connection,
// and a frame whose expansion ratio is beyond anything real text reaches is refused.

import (
	"bytes"
	"compress/flate"
	"errors"
	"io"
	"sync"
)

const (
	zlinkMark     = 0x5a // first byte of a compressed message
	zlinkMinBytes = 256  // shorter frames are never compressed
	// zlinkRatio and zlinkSlack bound the expansion: an inflated size above zlinkSlack +
	// zlinkRatio*compressed is refused. DEFLATE itself cannot exceed about 1032:1.
	zlinkRatio = 200
	zlinkSlack = 16 << 10
)

var errZlinkBomb = errors.New("wire: zlink frame inflates beyond the limits")

var zwriters = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(io.Discard, flate.BestSpeed)
	return w
}}

// zlinkEncode returns the compressed message for the plain frame b, or nil when b should go as it
// is (too short, too well expanded for the receiver's ratio cap, or no gain).
func zlinkEncode(b []byte) []byte {
	if len(b) < zlinkMinBytes {
		return nil
	}
	var buf bytes.Buffer
	buf.Grow(len(b)/2 + 16)
	buf.WriteByte(zlinkMark)
	w := zwriters.Get().(*flate.Writer)
	w.Reset(&buf)
	_, err := w.Write(b)
	if err == nil {
		err = w.Close()
	}
	zwriters.Put(w)
	if err != nil || buf.Len() >= len(b) {
		return nil
	}
	if len(b) > zlinkSlack+zlinkRatio*(buf.Len()-1) { // the receiver would refuse it
		return nil
	}
	return buf.Bytes()
}

// zlinkDecode inflates a compressed message, refusing more than limit bytes of output or a ratio
// beyond the caps.
func zlinkDecode(m []byte, limit int64) ([]byte, error) {
	if len(m) < 2 || m[0] != zlinkMark {
		return nil, errors.New("wire: bad zlink frame")
	}
	body := m[1:]
	max := int64(zlinkSlack) + int64(zlinkRatio)*int64(len(body))
	if limit < max {
		max = limit
	}
	r := flate.NewReader(bytes.NewReader(body))
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > max {
		return nil, errZlinkBomb
	}
	return out, nil
}

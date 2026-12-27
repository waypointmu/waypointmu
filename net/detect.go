// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/net/telnet"
)

// Detection finds the charset of a game that does not negotiate one (and that the player has not
// overridden): UTF-8 until the bytes say otherwise. It decides on the first chunk that has
// non-ASCII bytes and settles it:
//
//   - valid multibyte UTF-8 and no invalid high byte: UTF-8;
//   - invalid high bytes and no valid sequence: Windows-1252 (a superset of Latin-1 for text, with
//     the typographic quotes and dashes in 0x80-0x9F that games written for Windows send);
//   - both in one chunk: no decision (the lenient UTF-8 decoder shows the bad bytes as Latin-1).
//
// Later chunks can contradict a detection, at most maxFlips times in a connection, so a game that
// mixes the two cannot make the display flip back and forth on every line. ASCII-only text decides
// nothing. A sequence cut at the end of a chunk is judged with the bytes that follow it.
const maxFlips = 2

// scanUTF8 counts the well-formed multibyte sequences and the bytes that cannot be part of one in
// data. A sequence the data ends in is neither.
func scanUTF8(data []byte) (valid, bad int) {
	for i := 0; i < len(data); {
		b := data[i]
		if b < utf8.RuneSelf {
			i++
			continue
		}
		lo, hi, n := utf8Second(b)
		if n == 0 {
			bad++
			i++
			continue
		}
		j := i + 1
		for j < len(data) && j < i+n {
			x := data[j]
			if j == i+1 && (x < lo || x > hi) || j > i+1 && (x < 0x80 || x > 0xbf) {
				break
			}
			j++
		}
		switch {
		case j == i+n:
			valid++
		case j == len(data):
			return // incomplete at the end
		default:
			bad++
		}
		i = j
	}
	return
}

func hasHigh(data []byte) bool {
	for _, b := range data {
		if b >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

// detectCharset looks at the next bytes of text and switches the connection's charset when they
// settle it. Only a connection whose charset nobody chose (default or detected) is looked at.
func (c *Conn) detectCharset(data []byte) {
	if !hasHigh(data) && (c.dec == nil || !c.dec.Pending()) {
		return
	}
	snap := c.env.Snapshot()
	if snap.PrefCharset != "" || snap.StrictCharset {
		return
	}
	switch snap.CharsetSource {
	case "", telnet.CharsetDefault, telnet.CharsetDetected:
	default:
		return // negotiated or chosen
	}
	scan := data
	if c.dec != nil && c.dec.Pending() {
		scan = append(append([]byte(nil), c.dec.carry...), data...)
	}
	valid, bad := scanUTF8(scan)
	var to string
	switch {
	case snap.UTF8 && bad > 0 && valid == 0:
		to = "WINDOWS-1252"
	case snap.UTF8 && valid > 0 && bad == 0 && snap.CharsetSource != telnet.CharsetDetected:
		to = "UTF-8" // said once: it was UTF-8 all along, and now we know
	case !snap.UTF8 && valid > 0 && bad == 0:
		to = "UTF-8"
	default:
		return
	}
	if snap.CharsetSource == telnet.CharsetDetected && snap.Charset != to {
		if c.flips >= maxFlips {
			return
		}
		c.flips++
	}
	c.env.Do(func(e *telnet.EnvInfo) {
		e.Charset, e.UTF8, e.CharsetSource = to, to == "UTF-8", telnet.CharsetDetected
	})
	c.sink(telnet.Message{Proto: "charset", Name: to, Raw: telnet.CharsetDetected})
}

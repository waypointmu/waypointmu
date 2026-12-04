// SPDX-License-Identifier: GPL-3.0-or-later

// Package bufstore is the persistent output buffer: every world's scrollback as objects, with
// everything needed to draw it again exactly (docs/design/23-persistent-scrollback.md).
//
// A Record is one line as it was displayed: its spans (24-bit and palette colours, every
// attribute, whole links, tags), its kind (game, prompt, echo, script, system), its time, and
// whether it was gagged; the raw spans as the game sent them are kept too when a hilite or
// substitution changed them. Marks name positions in a world's buffer (a head's unread position,
// a bookmark), and the input history is kept per world beside the output.
//
// Storage is one SQLite file (the store package's driver and safety rules) with each record's
// JSON zstd-compressed. Appends are queued and written by a background goroutine in batched
// transactions (WAL, synchronous=FULL), so the caller never waits on the disk and a killed
// process loses at most the last batch while the file always opens again. Each world is bounded
// by a line count and the whole file by a byte cap; the oldest lines go first.
//
// Privacy: a Record with Private set and an input added as secret are never written. Callers
// pass lines typed with the game's echo off (passwords) as secret, and never record what is shown
// only to the person who ran a command (pairing codes).
//
// A Store is safe for concurrent use. It does file I/O and is not loop-owned: call it from a
// store worker or accept that Append only takes a mutex (it never touches the disk).
package bufstore

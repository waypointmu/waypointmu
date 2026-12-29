// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

// Position is how far a game's stream has been seen, for a transport that can take it up from
// there again (a relay): the game session, the bytes of its text without telnet commands, and the
// out-of-band messages counted.
type Position struct {
	Session string `json:"session"`
	Off     int64  `json:"off"`
	OOB     int64  `json:"oob"`
}

// Mark is what a transport says about the bytes it has just given, and an event of a Conn in that
// place in the stream. Replay: they are old (sent while nobody was listening, or sent again), so
// nothing in them is happening now. State: the replay is remembered state, not history. Gap: some of
// what was asked for could not be had. Pos: the stream as of these bytes, at a place it can be taken
// up from.
type Mark struct {
	Replay bool
	State  bool
	Gap    bool
	Pos    *Position
	// Done is a Marker's word that the replay ends with what was just read, so that its end is
	// known without waiting for the game to say something more. A Conn's events do not carry it:
	// their end of a replay is a Mark with Replay false.
	Done bool
}

// Marker is a transport's connection that marks its stream. Mark describes what the last Read
// returned; one Read never mixes replayed bytes with live ones. Gap is reported once.
type Marker interface{ Mark() Mark }

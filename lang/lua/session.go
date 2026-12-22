// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"

	"github.com/waypointmu/waypointmu/abi"

	wline "github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/session"
)

// SessionHost is the optional part of the Host behind wpmu.session (charset, set_charset, charsets,
// disconnect, feed, character, latency; and Mudlet's
// getServerEncoding, setServerEncoding, disconnect and feedTelnet): the world's game session
// (session.Session, or a client's own). A host without it gives scripts a wpmu.session whose calls
// answer nil and "no session". Every method runs on the engine loop.
type SessionHost = abi.SessionHost

// GameTypeHost is the optional part of a SessionHost behind session.game_type and set_game_type.
type GameTypeHost = abi.GameTypeHost

// ErrFeedConnected is what SessionHost.Feed returns (wrapped, or session.ErrConnected's text) while
// the world is connected: fed data would be mixed into the game's own stream.
var ErrFeedConnected = errors.New("the world is connected")

// ErrNoSession is returned when the host has no SessionHost.
var ErrNoSession = errors.New("no session")

// SessionHostOf is the host's SessionHost, or nil.
func (r *Runtime) SessionHostOf() SessionHost {
	sh, _ := r.host.(SessionHost)
	return sh
}

// CaptureHost is the optional part of a SessionHost behind wpmu.session.capture: a quiet read on
// the world's session (session.Capturer; on a session held by a relay, over SWP's capture.run).
// The host checks perm "session:capture" for owner (implicit for a world package in its own
// world) and calls done exactly once, on the loop.
type CaptureHost interface {
	Capture(world, owner string, cmds []string, o session.CaptureOptions, done func([]wline.Line, error))
}

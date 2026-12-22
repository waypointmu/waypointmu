// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"

	"github.com/waypointmu/waypointmu/abi"

	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/perm"

	"github.com/waypointmu/waypointmu/session"
)

// SessionHost reaches a world's game session (abi/session.go); the entries (charset, setCharset,
// charsets, disconnect, feed, character, latency, gameType, setGameType) are in the table.
type SessionHost = abi.SessionHost

// GameTypeHost is the optional part of a SessionHost behind session.gameType and setGameType.
type GameTypeHost = abi.GameTypeHost

// CaptureHost is the optional part of a SessionHost behind wpmu.session.capture: a quiet read on
// the world's session (session.Capturer; on a session held by a relay, the relay's, over SWP's
// capture.run). done runs exactly once; the realm has checked perm "session:capture" already.
type CaptureHost interface {
	Capture(world string, cmds []string, o session.CaptureOptions, done func([]line.Line, error))
}

var errNoSession = errors.New("no session")

// captureIn runs a quiet read on world's session: the commands are a[i], the options a[i+1]. The
// caller has checked the permissions.
func (r *Realm) captureIn(world string, a args, i int, done func(any, error)) {
	var cmds, opts any
	if len(a) > i {
		cmds = r.plainArg("capture", a[i])
	}
	if len(a) > i+1 {
		opts = r.plainArg("capture", a[i+1])
	}
	abi.RunCapture(r.captureFunc(), world, cmds, opts, done)
}

// captureFunc is the session host's quiet read (nil when the client has none).
func (r *Realm) captureFunc() abi.CaptureFunc {
	ch, ok := r.rt.rs.o.Sessions.(CaptureHost)
	if !ok {
		return nil
	}
	return ch.Capture
}

// captureCheck is captureFunc after the session:capture permission (nil when the client has no capture).
func (r *Realm) captureCheck() abi.CaptureFunc {
	f := r.captureFunc()
	if f == nil {
		return nil
	}
	return func(world string, cmds []string, o session.CaptureOptions, done func([]line.Line, error)) {
		if err := r.check(perm.SessionCapture); err != nil {
			done(nil, err)
			return
		}
		f(world, cmds, o, done)
	}
}

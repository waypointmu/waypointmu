// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/waypointmu/waypointmu/abi"
	"time"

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

// captureOpts reads wpmu.session.capture's options: {timeout (ms), accept, reject, visible, marker,
// color}. With color the promise resolves to one list of styled runs per line instead of strings.
func captureOpts(raw json.RawMessage) (session.CaptureOptions, error) {
	var o struct {
		Timeout float64 `json:"timeout"`
		Accept  string  `json:"accept"`
		Reject  string  `json:"reject"`
		Color   bool    `json:"color"`
		Visible bool    `json:"visible"`
		Marker  string  `json:"marker"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &o); err != nil {
			return session.CaptureOptions{}, fmt.Errorf("capture: options: %v", err)
		}
	}
	return session.CaptureOptions{Timeout: time.Duration(o.Timeout * float64(time.Millisecond)), Accept: o.Accept, Reject: o.Reject, Color: o.Color,
		Visible: o.Visible, Marker: o.Marker}, nil
}

// captureCmds reads the commands: one string or an array of strings.
func captureCmds(raw json.RawMessage) ([]string, error) {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, errors.New("capture: a command or an array of commands expected")
	}
	return many, nil
}

var errNoSession = errors.New("no session")

func init() {
	API = append(API, APIEntry{"session.capture", Async, []string{"cmds", "opts"}})
	// capture(cmds, {timeout, accept, visible, marker}) -> Promise<string[]>: the lines between the
	// markers (docs/design/03, "Capture: quiet reads").
	asyncFns["session.capture"] = func(r *Realm, a args, done func(any, error)) {
		if err := r.check(perm.SessionCapture); err != nil {
			done(nil, err)
			return
		}
		r.captureIn(r.rt.world, a, 0, done)
	}
}

// captureIn runs a quiet read on world's session: the commands are a[i], the options a[i+1]. The
// caller has checked the permissions.
func (r *Realm) captureIn(world string, a args, i int, done func(any, error)) {
	var raw0, raw1 json.RawMessage
	if len(a) > i {
		raw0 = a[i]
	}
	if len(a) > i+1 {
		raw1 = a[i+1]
	}
	cmds, err := captureCmds(raw0)
	if err != nil {
		done(nil, err)
		return
	}
	o, err := captureOpts(raw1)
	if err != nil {
		done(nil, err)
		return
	}
	h := r.rt.rs.o.Sessions
	if h == nil {
		done(nil, errNoSession)
		return
	}
	ch, ok := h.(CaptureHost)
	if !ok {
		done(nil, errors.New("capture is not available in this client"))
		return
	}
	ch.Capture(world, cmds, o, func(ls []line.Line, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		if o.Color {
			done(session.CaptureSpans(ls), nil)
			return
		}
		done(session.CaptureTexts(ls), nil)
	})
}

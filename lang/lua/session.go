// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"github.com/waypointmu/waypointmu/abi"
	"time"

	glua "github.com/waypointmu/gopher-lua"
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

// sessionTable is wpmu.session.
func (r *Runtime) sessionTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 6)
	fn := func(name string, f glua.LGFunction) { t.RawSetString(name, L.NewFunction(f)) }
	world := func() string { return r.cur.world }
	// capture(cmds [, {timeout=ms, accept=, visible=, marker=}]) -> lines | nil, err: a quiet read
	// (docs/design/03, "Capture: quiet reads"). The script is suspended until the END marker
	// arrives, so only where a script can wait (as wpmu.http.fetch).
	fn("capture", func(L *glua.LState) int {
		var cmds []string
		switch v := L.Get(1).(type) {
		case glua.LString:
			cmds = []string{string(v)}
		case *glua.LTable:
			n := v.Len()
			for i := 1; i <= n; i++ {
				s, isStr := v.RawGetInt(i).(glua.LString)
				if !isStr {
					L.ArgError(1, "an array of command strings expected")
				}
				cmds = append(cmds, string(s))
			}
		default:
			L.ArgError(1, "a command or an array of commands expected")
		}
		var o session.CaptureOptions
		switch v := L.Get(2).(type) {
		case *glua.LTable:
			if n, isNum := v.RawGetString("timeout").(glua.LNumber); isNum {
				o.Timeout = time.Duration(float64(n) * float64(time.Millisecond))
			}
			o.Accept = luaOptString(L, v, "accept")
			o.Reject = luaOptString(L, v, "reject")
			o.Marker = luaOptString(L, v, "marker")
			o.Visible = glua.LVAsBool(v.RawGetString("visible"))
		case *glua.LNilType:
		default:
			L.ArgError(2, "options table expected")
		}
		if !r.cur.live {
			L.Push(glua.LNil)
			L.Push(glua.LString("wpmu.session.capture: not while replaying"))
			return 2
		}
		ch, _ := r.SessionHostOf().(CaptureHost)
		if ch == nil {
			L.Push(glua.LNil)
			L.Push(glua.LString("capture is not available in this client"))
			return 2
		}
		w, n := r.Suspend(L, SuspendSpec{Fn: "wpmu.session.capture", Timeout: NoTimeout})
		ch.Capture(world(), so.name, cmds, o, func(ls []wline.Line, err error) {
			if err != nil {
				w.Resume(glua.LNil, glua.LString(err.Error()))
				return
			}
			lt := r.L.CreateTable(len(ls), 0)
			for _, x := range session.CaptureTexts(ls) {
				lt.Append(glua.LString(x))
			}
			// two values always: a resumed call's missing results are not filled with nil
			w.Resume(lt, glua.LNil)
		})
		return n
	})
	return t
}

// CaptureHost is the optional part of a SessionHost behind wpmu.session.capture: a quiet read on
// the world's session (session.Capturer; on a session held by a relay, over SWP's capture.run).
// The host checks perm "session:capture" for owner (implicit for a world package in its own
// world) and calls done exactly once, on the loop.
type CaptureHost interface {
	Capture(world, owner string, cmds []string, o session.CaptureOptions, done func([]wline.Line, error))
}

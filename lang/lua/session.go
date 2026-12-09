// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"time"

	glua "github.com/waypointmu/gopher-lua"
	wline "github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"
	"github.com/waypointmu/waypointmu/session"
)

// SessionHost is the optional part of the Host behind wpmu.session (charset, set_charset, charsets,
// disconnect, feed, character, latency; and Mudlet's
// getServerEncoding, setServerEncoding, disconnect and feedTelnet): the world's game session
// (session.Session, or a client's own). A host without it gives scripts a wpmu.session whose calls
// answer nil and "no session". Every method runs on the engine loop.
type SessionHost interface {
	// Charset is the session's charset, a canonical net.Charsets name ("UTF-8", "CP437").
	Charset(world string) string
	// SetCharset changes it now (net.Conn.SetCharset), and for the next connection;
	// net.ErrUnknownCharset for a name net.LookupCharset does not know.
	SetCharset(world, name string) error
	// Disconnect closes the world's connection (nil when it is not connected).
	Disconnect(world string) error
	// Feed parses data as if the game had sent it (net.Loopback through the session's normal line
	// path: telnet, charset, lines, triggers); ErrFeedConnected while the world is connected.
	Feed(world string, data []byte) error
	// CharacterName is the world's login character ("" when none is set).
	CharacterName(world string) string
	// Latency is how long the game took to answer the last timed write (net.Conn.Latency); 0
	// before any measurement.
	Latency(world string) time.Duration
}

// GameTypeHost is the optional part of a SessionHost behind wpmu.session.game_type and
// set_game_type: the connection's game type (session.Detector).
type GameTypeHost interface {
	GameType(world string) session.GameType
	SetGameType(world, gameType string) error
}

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
	ok := func(L *glua.LState, err error) int {
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(glua.LTrue)
		return 1
	}
	fn("charset", func(L *glua.LState) int {
		sh := r.SessionHostOf()
		if sh == nil {
			return ok(L, ErrNoSession)
		}
		L.Push(glua.LString(sh.Charset(world())))
		return 1
	})
	fn("charsets", func(L *glua.LState) int {
		names := net.Charsets()
		lt := L.CreateTable(len(names), 0)
		for _, n := range names {
			lt.Append(glua.LString(n))
		}
		L.Push(lt)
		return 1
	})
	fn("set_charset", func(L *glua.LState) int {
		name := L.CheckString(1)
		if !r.cur.live {
			L.Push(glua.LFalse) // side effects are off for replayed lines
			return 1
		}
		sh := r.SessionHostOf()
		if sh == nil {
			return ok(L, ErrNoSession)
		}
		return ok(L, sh.SetCharset(world(), name))
	})
	fn("disconnect", func(L *glua.LState) int {
		if !r.cur.live {
			L.Push(glua.LFalse) // side effects are off for replayed lines
			return 1
		}
		sh := r.SessionHostOf()
		if sh == nil {
			return ok(L, ErrNoSession)
		}
		return ok(L, sh.Disconnect(world()))
	})
	fn("character", func(L *glua.LState) int {
		sh := r.SessionHostOf()
		if sh == nil {
			return ok(L, ErrNoSession)
		}
		if n := sh.CharacterName(world()); n != "" {
			L.Push(glua.LString(n))
			return 1
		}
		L.Push(glua.LNil)
		return 1
	})
	// game_type() -> {type, family, name, source, confidence, signal, detected, ...}
	fn("game_type", func(L *glua.LState) int {
		g, _ := r.SessionHostOf().(GameTypeHost)
		if g == nil {
			return ok(L, ErrNoSession)
		}
		L.Push(toLua(L, g.GameType(world()).Fields()))
		return 1
	})
	// set_game_type(type): "" or "auto" lets detection decide again (this connection only)
	fn("set_game_type", func(L *glua.LState) int {
		t := L.CheckString(1)
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		g, _ := r.SessionHostOf().(GameTypeHost)
		if g == nil {
			return ok(L, ErrNoSession)
		}
		return ok(L, g.SetGameType(world(), t))
	})
	fn("latency", func(L *glua.LState) int {
		sh := r.SessionHostOf()
		if sh == nil {
			return ok(L, ErrNoSession)
		}
		L.Push(glua.LNumber(sh.Latency(world()).Seconds()))
		return 1
	})
	// feed(data [, codes]): codes turns "<T_IAC>"-style names into bytes (telnet.ParseCodes)
	fn("feed", func(L *glua.LState) int {
		data := []byte(L.CheckString(1))
		if L.OptBool(2, false) {
			data = telnet.ParseCodes(data)
		}
		if !r.cur.live {
			L.Push(glua.LFalse) // side effects are off for replayed lines
			return 1
		}
		sh := r.SessionHostOf()
		if sh == nil {
			return ok(L, ErrNoSession)
		}
		return ok(L, sh.Feed(world(), data))
	})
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

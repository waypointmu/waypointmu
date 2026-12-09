// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/perm"

	"github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"
	"github.com/waypointmu/waypointmu/session"
)

// SessionHost reaches a world's game session for wpmu.session.charset, setCharset, charsets,
// disconnect, feed, character and latency (docs/design/03, session). It has the same shape as lang/lua's SessionHost,
// so one client type serves both bindings. Calls happen on the loop.
type SessionHost interface {
	Charset(world string) string
	SetCharset(world, name string) error
	Disconnect(world string) error
	Feed(world string, data []byte) error
	CharacterName(world string) string
	Latency(world string) time.Duration
}

var sessionAPI = []APIEntry{
	{"session.charset", Sync, nil},
	{"session.setCharset", Sync, []string{"name"}},
	{"session.charsets", Sync, nil},
	{"session.disconnect", Sync, nil},
	{"session.feed", Sync, []string{"data", "opts"}},
	{"session.character", Sync, nil},
	{"session.latency", Sync, nil},
	{"session.gameType", Sync, nil},
	{"session.setGameType", Sync, []string{"type"}},
	{"session.capture", Async, []string{"cmds", "opts"}},
}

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

// GameTypeHost is the optional part of a SessionHost behind wpmu.session.gameType and
// setGameType: the connection's game type (session.Detector). The same shape as lang/lua's.
type GameTypeHost interface {
	GameType(world string) session.GameType
	SetGameType(world, gameType string) error
}

var errNoSession = errors.New("no session")

func init() {
	API = append(API, sessionAPI...)
	host := func(r *Realm) (SessionHost, error) {
		if h := r.rt.rs.o.Sessions; h != nil {
			return h, nil
		}
		return nil, errNoSession
	}
	fns := map[string]syncFn{
		"session.charset": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			return h.Charset(r.rt.world), nil
		},
		"session.setCharset": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			return nil, h.SetCharset(r.rt.world, a.str(0))
		},
		"session.character": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			if n := h.CharacterName(r.rt.world); n != "" {
				return n, nil
			}
			return nil, nil
		},
		"session.latency": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			return h.Latency(r.rt.world).Seconds(), nil
		},
		"session.gameType": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			g, ok := h.(GameTypeHost)
			if !ok {
				return nil, errNoSession
			}
			return g.GameType(r.rt.world).Fields(), nil
		},
		"session.setGameType": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			g, ok := h.(GameTypeHost)
			if !ok {
				return nil, errNoSession
			}
			return nil, g.SetGameType(r.rt.world, a.str(0))
		},
		"session.charsets": func(r *Realm, a args) (any, error) { return net.Charsets(), nil },
		"session.disconnect": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			return nil, h.Disconnect(r.rt.world)
		},
		// feed(data, {codes}): data is a string (its UTF-8 bytes) or an array of byte values;
		// codes turns "<T_IAC>"-style names into bytes (telnet.ParseCodes)
		"session.feed": func(r *Realm, a args) (any, error) {
			h, err := host(r)
			if err != nil {
				return nil, err
			}
			var data []byte
			switch v := a.any(0).(type) {
			case string:
				data = []byte(v)
			case []any:
				for _, x := range v {
					n, ok := x.(float64)
					if !ok || n < 0 || n > 255 || n != float64(int(n)) {
						return nil, fmt.Errorf("feed: byte values 0-255 expected")
					}
					data = append(data, byte(n))
				}
			default:
				return nil, fmt.Errorf("feed: a string or an array of bytes expected")
			}
			if o, ok := a.any(1).(map[string]any); ok && o["codes"] == true {
				data = telnet.ParseCodes(data)
			}
			return nil, h.Feed(r.rt.world, data)
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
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

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"fmt"
	"time"

	"github.com/itsnotyoutoday/waypointmu/net"
	"github.com/itsnotyoutoday/waypointmu/net/telnet"
	"github.com/itsnotyoutoday/waypointmu/session"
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
}

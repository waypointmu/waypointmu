// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"time"

	"github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"
	"github.com/waypointmu/waypointmu/session"
)

// SessionHost reaches a world's game session for wpmu.session.* (docs/design/03, session). One
// client type serves every engine. Calls happen on the loop.
type SessionHost interface {
	Charset(world string) string
	SetCharset(world, name string) error
	Disconnect(world string) error
	Feed(world string, data []byte) error
	CharacterName(world string) string
	Latency(world string) time.Duration
}

// GameTypeHost is the optional part of a SessionHost behind session.gameType and setGameType: the
// connection's game type (session.Detector).
type GameTypeHost interface {
	GameType(world string) session.GameType
	SetGameType(world, gameType string) error
}

// ConnectionInfo is where a world's game session goes (session.connection).
type ConnectionInfo struct {
	Host      string
	Port      int
	Connected bool
	TLS       bool
}

// ConnectionHost is the optional part of a SessionHost behind session.connection. ok is false
// for a world with no session.
type ConnectionHost interface {
	Connection(world string) (info ConnectionInfo, ok bool)
}

var errNoSession = errors.New("no session")

func sessionHost(c Ctx) (SessionHost, error) {
	if h := c.Hosts().Session; h != nil {
		return h, nil
	}
	return nil, errNoSession
}

func gameTypeHost(c Ctx) (GameTypeHost, error) {
	h, err := sessionHost(c)
	if err != nil {
		return nil, err
	}
	g, ok := h.(GameTypeHost)
	if !ok {
		return nil, errNoSession
	}
	return g, nil
}

func init() {
	Register(
		&Entry{Path: "session.charset", Kind: Sync, Params: []Param{}, Result: "string", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns the session's character set.",
			Handler: func(c Ctx, _ Args) (any, error) {
				h, err := sessionHost(c)
				if err != nil {
					return nil, err
				}
				return h.Charset(c.World()), nil
			}},
		&Entry{Path: "session.setCharset", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}}, Result: "", Needs: nil, Effects: true, LuaPath: "session.set_charset",
			PermDoc: "not for packages (standard packages)",
			Doc:     "Changes the session's character set.",
			Handler: func(c Ctx, a Args) (any, error) {
				h, err := sessionHost(c)
				if err != nil {
					return nil, err
				}
				return nil, h.SetCharset(c.World(), a.Str(0))
			}},
		&Entry{Path: "session.charsets", Kind: Sync, Params: []Param{}, Result: "array", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Lists the character sets the client supports.",
			Handler: func(c Ctx, _ Args) (any, error) { return net.Charsets(), nil }},
		&Entry{Path: "session.disconnect", Kind: Sync, Params: []Param{}, Result: "", Needs: nil, Effects: false,
			PermDoc: "not for packages (standard packages)",
			Doc:     "Closes the connection.",
			Handler: func(c Ctx, _ Args) (any, error) {
				h, err := sessionHost(c)
				if err != nil {
					return nil, err
				}
				return nil, h.Disconnect(c.World())
			}},
		&Entry{Path: "session.feed", Kind: Sync, Params: []Param{{Name: "data", Type: "any"}, {Name: "opts", Type: "object", Optional: true}}, Result: "", Needs: nil, Effects: true,
			PermDoc: "not for packages (standard packages)",
			Doc:     "Feeds bytes into the session as if the game sent them.",
			Handler: func(c Ctx, a Args) (any, error) {
				h, err := sessionHost(c)
				if err != nil {
					return nil, err
				}
				// data is a string (its UTF-8 bytes) or an array of byte values; the second argument is
				// {codes: true} or just true: "<T_IAC>"-style names become bytes (telnet.ParseCodes)
				var data []byte
				switch v := a.at(0).(type) {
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
				codes := false
				switch o := a.at(1).(type) {
				case map[string]any:
					codes = o["codes"] == true
				case bool:
					codes = o
				}
				if codes {
					data = telnet.ParseCodes(data)
				}
				return nil, h.Feed(c.World(), data)
			}},
		&Entry{Path: "session.character", Kind: Sync, Params: []Param{}, Result: "string", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns the character name of the session.",
			Handler: func(c Ctx, _ Args) (any, error) {
				h, err := sessionHost(c)
				if err != nil {
					return nil, err
				}
				if n := h.CharacterName(c.World()); n != "" {
					return n, nil
				}
				return nil, nil
			}},
		&Entry{Path: "session.latency", Kind: Sync, Params: []Param{}, Result: "number", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns the measured round-trip time.",
			Handler: func(c Ctx, _ Args) (any, error) {
				h, err := sessionHost(c)
				if err != nil {
					return nil, err
				}
				return h.Latency(c.World()).Seconds(), nil
			}},
		&Entry{Path: "session.connection", Kind: Sync, Params: []Param{}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns where the world's session goes: {host, port, connected, tls}; host and port are the world's settings, also while it is not connected. Nothing for a world with no session.",
			Handler: func(c Ctx, _ Args) (any, error) {
				h, err := sessionHost(c)
				if err != nil {
					return nil, err
				}
				ch, ok := h.(ConnectionHost)
				if !ok {
					return nil, errNoSession
				}
				i, ok := ch.Connection(c.World())
				if !ok {
					return nil, nil
				}
				return map[string]any{"host": i.Host, "port": i.Port, "connected": i.Connected, "tls": i.TLS}, nil
			}},
		&Entry{Path: "session.gameType", Kind: Sync, Params: []Param{}, Result: "object", Needs: nil, Effects: false, LuaPath: "session.game_type",
			PermDoc: "none",
			Doc:     "Returns the world's game type.",
			Handler: func(c Ctx, _ Args) (any, error) {
				g, err := gameTypeHost(c)
				if err != nil {
					return nil, err
				}
				return g.GameType(c.World()).Fields(), nil
			}},
		&Entry{Path: "session.setGameType", Kind: Sync, Params: []Param{{Name: "type", Type: "string"}}, Result: "", Needs: nil, Effects: true, LuaPath: "session.set_game_type",
			PermDoc: "not for packages (standard packages)",
			Doc:     "Changes the world's game type.",
			Handler: func(c Ctx, a Args) (any, error) {
				g, err := gameTypeHost(c)
				if err != nil {
					return nil, err
				}
				return nil, g.SetGameType(c.World(), a.Str(0))
			}},
	)
}

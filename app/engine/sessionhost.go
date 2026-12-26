// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"github.com/waypointmu/waypointmu/abi"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
	gnet "github.com/waypointmu/waypointmu/net"
)

// The world's game session as scripts reach it (lua.SessionHost and js.SessionHost:
// wpmu.session.*, Mudlet's getServerEncoding, setServerEncoding, disconnect, feedTelnet,
// getCharacterName and getNetworkLatency). Everything runs on the engine loop.

var errNoWorldSession = errors.New("no session for this world")

// sessCharset is the session's charset: the connection's while connected, else the one a script
// chose, else the world's setting.
func (e *Engine) sessCharset(world string) string {
	s := e.sessionOf(world)
	if s == nil {
		return "UTF-8"
	}
	if s.conn != nil && s.open() {
		return s.conn.Charset()
	}
	if s.loop != nil {
		return s.loop.Charset()
	}
	name, _ := s.offlineCharset()
	return name
}

func (e *Engine) sessSetCharset(world, name string) error {
	canon := gnet.CharsetAuto
	if !strings.EqualFold(strings.TrimSpace(name), gnet.CharsetAuto) {
		cs, err := gnet.LookupCharset(name)
		if err != nil {
			return err
		}
		canon = cs.Name()
	}
	s := e.sessionOf(world)
	if s == nil {
		return errNoWorldSession
	}
	s.charset = canon // "auto" too: automatic for this connection whatever the world says
	if s.loop != nil {
		_ = s.loop.SetCharset(canon)
	}
	if s.conn != nil && s.open() {
		err := s.conn.SetCharset(canon)
		e.charsetNotice(s)
		e.publish(s)
		return err
	}
	return nil
}

// sessFeed parses data as if the game had sent it, through the session's own event path. Only
// while the world is not connected.
func (e *Engine) sessFeed(world string, data []byte) error {
	s := e.sessionOf(world)
	if s == nil {
		return errNoWorldSession
	}
	if s.open() || s.conn != nil && !s.dead() {
		return lua.ErrFeedConnected
	}
	if s.loop == nil {
		s.loop = gnet.NewLoopback(gnet.Options{})
		_ = s.loop.SetCharset(e.sessCharset(world))
	}
	return s.loop.Feed(data, func(ev gnet.Event) { e.onNet(s, ev) })
}

// sessDisconnect closes the world's connection as /dc does; nothing when it is not connected.
func (e *Engine) sessDisconnect(world string) error {
	if s := e.sessionOf(world); s == nil || !s.open() {
		return nil
	}
	return e.host.Disconnect(world)
}

func (e *Engine) sessCharacter(world string) string {
	if s := e.sessionOf(world); s != nil {
		return s.world.Character
	}
	return ""
}

func (e *Engine) sessLatency(world string) time.Duration {
	if s := e.sessionOf(world); s != nil && s.conn != nil {
		return s.conn.Latency()
	}
	return 0
}

func (e *Engine) sessConnection(world string) (abi.ConnectionInfo, bool) {
	s := e.sessionOf(world)
	if s == nil {
		return abi.ConnectionInfo{}, false
	}
	return abi.ConnectionInfo{Host: s.world.Host, Port: s.port(), Connected: s.open(), TLS: s.world.SSL}, true
}

func (h luaHost) Connection(world string) (abi.ConnectionInfo, bool) {
	return h.e.sessConnection(world)
}
func (j jsSessions) Connection(world string) (abi.ConnectionInfo, bool) {
	return j.e.sessConnection(world)
}

func (h luaHost) Charset(world string) string          { return h.e.sessCharset(world) }
func (h luaHost) SetCharset(world, name string) error  { return h.e.sessSetCharset(world, name) }
func (h luaHost) Feed(world string, data []byte) error { return h.e.sessFeed(world, data) }
func (h luaHost) Disconnect(world string) error        { return h.e.sessDisconnect(world) }
func (h luaHost) CharacterName(world string) string    { return h.e.sessCharacter(world) }
func (h luaHost) Latency(world string) time.Duration   { return h.e.sessLatency(world) }

// jsSessions adapts the engine to js.SessionHost.
type jsSessions struct{ e *Engine }

func (j jsSessions) Charset(world string) string          { return j.e.sessCharset(world) }
func (j jsSessions) SetCharset(world, name string) error  { return j.e.sessSetCharset(world, name) }
func (j jsSessions) Feed(world string, data []byte) error { return j.e.sessFeed(world, data) }
func (j jsSessions) Disconnect(world string) error        { return j.e.sessDisconnect(world) }
func (j jsSessions) CharacterName(world string) string    { return j.e.sessCharacter(world) }
func (j jsSessions) Latency(world string) time.Duration   { return j.e.sessLatency(world) }

var (
	_ lua.SessionHost = luaHost{}
	_ js.SessionHost  = jsSessions{}

	_ abi.ConnectionHost = luaHost{}
	_ abi.ConnectionHost = jsSessions{}
)

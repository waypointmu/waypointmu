// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/lang/tf"
	wsess "github.com/waypointmu/waypointmu/session"
)

// gametype.go wires the engine's game-type detection (waypointmu session.Detector, waypointmu
// docs/design/26) into the client: every connection has a Detector fed with the world's lines,
// MSSP and GMCP; the world's override is WorldSpec.GameType (worlds' gameType); the window sees the
// result in SessionInfo (gameType, gameFamily...), and the Object Editor module follows the family.

// gameTypeProbeDelay is how long after a connect line the version probe waits (squatClient's 3 s);
// gameTypeProbeWait how long its answer is waited for.
var (
	gameTypeProbeDelay = 3 * time.Second
	gameTypeProbeWait  = 4 * time.Second
)

// gameTypeStart gives a new connection its detector.
func (e *Engine) gameTypeStart(s *session) {
	s.gt = wsess.NewDetector(s.gameTypeOwn, s.world.Type)
	s.gtLast = s.gt.Result()
}

// gameTypeChanged tells the window, DevTools and the world's scripts when the result moved.
func (e *Engine) gameTypeChanged(s *session) {
	if s.gt == nil {
		return
	}
	g := s.gt.Result()
	if g == s.gtLast {
		return
	}
	s.gtLast = g
	e.devtoolsEvent(s.id(), "session.gametype", "engine", g.Fields())
	e.luaEvent(s.id(), "gametype", g.Fields())
	e.publish(s)
	if g.Type != "" {
		e.userWidgetsReconcile(s.id()) // the widgets whose rules name this kind of game show or go
		e.userWidgetsChanged()         // what a game of this family is offered may differ
		// packages whose auto-add rule names this game type (waypointmu 25 1.1a)
		e.pkgManager().GameTypeSettled(s.id(), g.Type)
	}
}

// gameTypeLine feeds one line of the game's text; true hides it (the probe's answer).
func (e *Engine) gameTypeLine(s *session, plain string) bool {
	if s.gt == nil {
		return false
	}
	changed, gag := s.gt.Line(plain)
	if changed {
		e.gameTypeChanged(s)
	}
	return gag
}

// gameTypeMessage feeds MSSP and GMCP.
func (e *Engine) gameTypeMessage(s *session, proto, name, raw string, value any) {
	if s.gt == nil {
		return
	}
	var changed bool
	switch proto {
	case "mssp":
		v, _ := value.(string)
		changed = s.gt.MSSP(name, v)
	case "gmcp":
		changed = s.gt.GMCP(name, raw)
	}
	if changed {
		e.gameTypeChanged(s)
	}
}

// gameTypeSent notes a line sent to the game: a connect line (the login, or one the player typed)
// schedules the version probe.
func (e *Engine) gameTypeSent(s *session, text string) {
	if s.gt == nil || !wsess.IsConnectLine(text) || !s.gt.ProbeDue() {
		return
	}
	s.gtGen++
	gen := s.gtGen
	e.loop.After(gameTypeProbeDelay+s.loginDelay, func() { e.gameTypeProbe(s, gen); e.afterTask() })
}

func (e *Engine) gameTypeProbe(s *session, gen int) {
	if e.sessions[s.id()] != s || !s.open() || s.gtGen != gen || !s.gt.ProbeDue() {
		return
	}
	if err := s.sendLine(s.gt.Probe()); err != nil {
		s.gt.ProbeExpired()
		return
	}
	e.loop.After(gameTypeProbeWait, func() {
		if s.gtGen == gen {
			s.gt.ProbeExpired()
		}
		e.afterTask()
	})
}

// GameType is a world's game type (its connection's; false when it has none). A world a relay
// holds answers from what the relay settled (attGame, the source the widget rules use): the id may
// be its relay key, its tab or the world the interpreter acts for; a type not yet known is an empty
// result, with true.
func (e *Engine) GameType(id string) (wsess.GameType, bool) {
	if s := e.sessionOf(id); s != nil {
		if s.gt == nil {
			return wsess.GameType{}, false
		}
		return s.gt.Result(), true
	}
	if aw := e.attached(id); aw != nil {
		return e.attachedGameType(aw), true
	}
	if v, ok := e.world(id); ok && v.att != nil {
		return e.attachedGameType(v.att), true
	}
	return wsess.GameType{}, false
}

// attachedGameType is an attached world's game type as scripts see it: the relay's (or the saved
// world's) type with its family and menu name; empty while nothing is known.
func (e *Engine) attachedGameType(aw *attWorld) wsess.GameType {
	g := e.attGame(aw)
	if !g.Known {
		return wsess.GameType{}
	}
	src, conf := aw.info.GameTypeSource, 0.9
	if aw.info.GameType == "" || !wsess.ValidGameType(aw.info.GameType) {
		src, conf = wsess.GameSourceWorld, 1 // the saved world's own choice
	}
	if src == "" {
		src = wsess.GameSourceBanner
	}
	return wsess.GameType{Type: g.Type, Family: g.Family, Name: wsess.GameTypeName(g.Type), Source: src,
		Confidence: conf, Signal: "relay " + aw.relay}
}

// setGameType chooses the game type for a connection ("" or auto: detect). Loop-owned.
func (e *Engine) setGameType(id, t string) error {
	s := e.sessions[id]
	if s == nil && e.attached(id) != nil {
		// the relay protocol carries no game-type setting from a client: say so, not nothing
		return errors.New(id + " is held by a relay: its game type is the relay's, or the saved world's (Worlds dialog)")
	}
	if s == nil || s.gt == nil {
		return errors.New(id + " is not connected")
	}
	if _, err := s.gt.SetOverride(t, wsess.GameSourceUser); err != nil {
		return err
	}
	e.gameTypeChanged(s)
	return nil
}

// SetGameType is the window's setGameType: the tab's choice, for this connection only.
func (e *Engine) SetGameType(id, t string) error {
	var err error
	if derr := e.Do(func() { err = e.setGameType(id, strings.TrimSpace(t)) }); derr != nil {
		return derr
	}
	return err
}

// SetWorldGameType follows a saved world's new game type for its live connection (the Worlds
// dialog saved it): the world's override, or detection again for "".
func (e *Engine) SetWorldGameType(worldID, t string) {
	_ = e.Do(func() {
		for _, s := range e.sessions {
			if s.worldID != worldID || s.gt == nil {
				continue
			}
			s.gameTypeOwn = t
			if _, err := s.gt.SetOverride(t, wsess.GameSourceWorld); err == nil {
				e.gameTypeChanged(s)
			}
		}
	})
}

func (e *Engine) installGameType() {
	tf.RegisterGameType(e.in, tf.GameTypeAccess{Get: e.GameType, Set: e.setGameType, Echo: e.echo})
}

func (h luaHost) GameType(w string) wsess.GameType {
	g, _ := h.e.GameType(w)
	return g
}
func (h luaHost) SetGameType(w, t string) error { return h.e.setGameType(w, t) }
func (j jsSessions) GameType(w string) wsess.GameType {
	g, _ := j.e.GameType(w)
	return g
}
func (j jsSessions) SetGameType(w, t string) error { return j.e.setGameType(w, t) }

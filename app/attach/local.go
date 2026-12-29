// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// local.go: an attached world's packages and scripts run on this computer (waypointmu
// docs/design/25-package-scope-activation.md 5.3; internal/engine attached.go). Each link's sink is
// a front/remote Local around the conn: the relay's stream runs through the local engine's
// pipeline on its loop, and the conn shows what the scripts leave. What they send goes back over
// the link through the Local: what the user typed always, automatic sends only from the session's
// primary display (head.scripts), with one notice on the others.
//
// Mudlet echoes a script's send into the output; the relay echoes every line it is sent, too. The
// engine says which sends it echoed (Echoed), and the relay's echo of each is dropped here once.

import (
	"context"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/session"

	"github.com/waypointmu/waypointmu/app/engine"
)

// echoWait is how long a shown send waits for the relay's echo of it.
const echoWait = 10 * time.Second

// sentEcho is a send this window showed already.
type sentEcho struct {
	text string
	at   time.Time
}

// localScripts is the engine's link to a relay's worlds (engine.AttachedLink): the conn's Local.
type localScripts struct{ c *conn }

var _ engine.AttachedLink = localScripts{}

func (l localScripts) Send(world, text string) error      { return l.c.local.Send(world, text) }
func (l localScripts) SendTyped(world, text string) error { return l.c.local.SendTyped(world, text) }
func (l localScripts) SendGMCP(world, pkg, data string) error {
	return l.c.local.SendGMCP(world, pkg, data)
}
func (l localScripts) Typed(world string, fn func()) { l.c.local.Typed(world, fn) }
func (l localScripts) Auto(world string) bool        { return l.c.local.Auto(world) }

// Capture runs a quiet read on world's session in the relay's engine (remote.Link.Capture over
// SWP's capture.run, waypointmu 05): the relay diverts the lines; done gets their text, from the
// link's goroutine.
func (l localScripts) Capture(world string, cmds []string, o session.CaptureOptions, done func([]string, error)) {
	rid, ok := l.c.local.Session(world)
	if !ok {
		done(nil, session.ErrCaptureEnded)
		return
	}
	link := l.c.link
	wait := o.Timeout
	if wait <= 0 {
		wait = session.DefaultCaptureTimeout
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), min(wait, remote.MaxRemoteCaptureTimeout)+10*time.Second)
		defer cancel()
		done(link.Capture(ctx, rid, cmds, o))
	}()
}

// Echoed records that this window showed text being sent to world.
func (l localScripts) Echoed(world, text string) {
	rid, ok := l.c.local.Session(world)
	if !ok {
		return
	}
	c := l.c
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.echoes == nil {
		c.echoes = map[string][]sentEcho{}
	}
	c.echoes[rid] = append(fresh(c.echoes[rid], now), sentEcho{text: strings.TrimSpace(text), at: now})
}

// fresh drops the echoes that waited too long.
func fresh(es []sentEcho, now time.Time) []sentEcho {
	i := 0
	for i < len(es) && now.Sub(es[i].at) > echoWait {
		i++
	}
	return es[i:]
}

// takeEcho reports whether an echo line of session rid is one this window showed already, and
// forgets it.
func (c *conn) takeEcho(rid, text string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.echoes[rid]) == 0 {
		return false
	}
	es := fresh(c.echoes[rid], time.Now())
	text = strings.TrimSpace(text)
	for i, e := range es {
		if e.text == text {
			c.echoes[rid] = append(es[:i:i], es[i+1:]...)
			return true
		}
	}
	c.echoes[rid] = es
	return false
}

// localWM reports whether this computer's scripts arrange session rid's tab.
func (c *conn) localWM(rid string) bool {
	return c.local != nil && c.s.o.Scripts != nil && rid != "" && c.s.o.Scripts.LocalWM(c.pre.id(rid))
}

// Show puts a line an attached world's local scripts wrote on its tab (shown, not kept: the
// relay's scrollback holds the game's text).
func (s *Service) Show(id string, spans []gui.Span) {
	c, _, err := s.connOf(id)
	if err != nil {
		return
	}
	l := gui.Line{Kind: gui.KindSystem, Session: id, Spans: spans, Ts: time.Now().UnixMilli()}
	_ = c.gh.Deliver([]head.Message{{Class: head.Ephemeral, Session: id, Payload: l}})
}

// ShowGame is Show for lines in the game's own output style (what /recall brings back from the
// world's history): shown, not kept, and not client text.
func (s *Service) ShowGame(id string, spans []gui.Span) {
	c, _, err := s.connOf(id)
	if err != nil {
		return
	}
	l := gui.Line{Kind: gui.KindGame, Session: id, Spans: spans, Ts: time.Now().UnixMilli()}
	_ = c.gh.Deliver([]head.Message{{Class: head.Ephemeral, Session: id, Payload: l}})
}

// Secret reports whether a session's game turned echo off (a password prompt): what is typed
// then goes to the relay as it is, with SWP's noEcho, never through local scripts.
func (s *Service) Secret(id string) bool {
	c, rid, err := s.connOf(id)
	return err == nil && c.remoteEcho(rid)
}

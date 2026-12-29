// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// resume.go: what a relay sends again or kept back when a game is taken up. The connection marks
// it (net.Mark), and nothing in it is happening now: gags and highlights apply to its lines and no
// trigger body, hook, send, sound or notification runs; its GMCP fills the store without raising an
// event, and once it is all in, the newest value of each piece of state (the room, the vitals) is
// given to listeners once, and its history to whoever asked for it in one batch (history.go).

import (
	"slices"
	"strings"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/front/gui"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// oldStream is a session's account of replayed data.
type oldStream struct {
	on    bool // a replay is being handled
	state bool // and it is remembered state, not history
	pend  bool // the partial line began in one

	// the state seen in the replay, to be given once it is all in (oldstate.go)
	msgs  []oldMessage
	msdp  []string
	msdpV map[string]any
}

// old reports whether what is being handled was replayed.
func (e *Engine) old() bool { return e.replaying || e.att.replay }

// asOld marks what follows on the loop as replayed until the returned func runs.
func (e *Engine) asOld(s *session) func() {
	was, on := e.replaying, s.old.on
	e.replaying, s.old.on = true, true
	return func() { e.replaying, s.old.on = was, on }
}

// onMark follows the connection's account of its stream. On the loop.
func (e *Engine) onMark(s *session, m gnet.Mark) {
	if s.dead() {
		return
	}
	if m.Gap {
		e.historyGap(s.id())
		e.show(s, gui.Line{Kind: gui.KindSystem, Spans: []gui.Span{{S: "% Some of what the game sent while you were away is no longer available."}}})
	}
	if m.Pos != nil {
		defer e.seenTo(s, *m.Pos) // after a replay that ends here has been delivered
	}
	switch {
	case m.Replay && !s.old.on:
		s.old.on, s.old.state = true, m.State
		e.gm.SetQuiet(s.id(), true)
	case m.Replay:
		s.old.state = m.State
	case m.Gap && !s.old.on: // nothing to replay, and some of it gone
		done := e.asOld(s)
		e.deliverHistory(s.id())
		done()
	case s.old.on:
		s.old.on, s.old.state = false, false
		e.gm.SetQuiet(s.id(), false)
		e.endReplay(s)
	}
}

// dropReplay forgets a replay the connection ended in the middle of.
func (e *Engine) dropReplay(s *session) {
	if !s.old.on {
		return
	}
	s.old = oldStream{}
	e.gm.SetQuiet(s.id(), false)
	e.dropHistory(s.id())
}

// endReplay delivers what a replay left: the history in one batch, then the state as it stands.
func (e *Engine) endReplay(s *session) {
	old := s.old
	s.old.msgs, s.old.msdp, s.old.msdpV = nil, nil, nil
	defer e.asOld(s)() // a listener drawing the state sends nothing for it either
	s.old.on = true
	e.deliverHistory(s.id())
	for _, m := range old.msgs {
		e.gmcpFeed(s, m.name, m.raw)
		var data any
		if m.raw != "" {
			data = jsonValue(m.raw)
		}
		e.emitOnce(s.id(), "gmcp", map[string]any{"session": s.id(), "package": m.name, "data": data, "replay": true})
	}
	for _, name := range old.msdp {
		e.withWorld(s, func() { e.gm.FeedMSDP(s.id(), name, old.msdpV[name]) })
	}
}

// oldGMCP takes a replayed message: into the store, silently.
func (e *Engine) oldGMCP(s *session, name, raw string) {
	// An old welcome is not this connection's: taken for one, the greeting would not be repeated
	// and the subscriptions never sent (nothing goes out while a replay is handled).
	if strings.EqualFold(name, "GNext.Core.Welcome") {
		return
	}
	e.gmcpFeed(s, name, raw)
	e.providesMessage(s.id(), name)
	if !s.old.state {
		e.keepHistoryGMCP(s.id(), name, raw)
	}
	s.old.msgs = foldState(s.old.msgs, name, raw)
}

// oldMSDP takes a replayed variable. MSDP variables are all state.
func (e *Engine) oldMSDP(s *session, name string, value any) {
	e.withWorld(s, func() { e.gm.FeedMSDP(s.id(), name, value) })
	if s.old.msdpV == nil {
		s.old.msdpV = map[string]any{}
	}
	if !slices.Contains(s.old.msdp, name) {
		s.old.msdp = append(s.old.msdp, name)
	}
	s.old.msdpV[name] = value
}

// oldScriptLine is scriptLine for a replayed line: Lua's gags and styles, and no handler.
func (e *Engine) oldScriptLine(world string, spans []gui.Span, tfGag bool) lineResult {
	if !e.luaActive(world) {
		return lineResult{}
	}
	rt, ok := e.sc.lua.Lookup(world)
	if !ok {
		return lineResult{}
	}
	res := rt.OnLine(world, proto.Line{Spans: protoSpans(spans), Gag: tfGag}, false)
	out := guiSpans(res.Spans)
	return lineResult{gag: res.Gag && !tfGag, changed: !slices.Equal(out, spans), spans: out, after: res.After}
}

// showOldLine shows a replayed game line: kept in history and logs like any other, marked so that
// the window tells nobody of it, and with none of the activity hooks.
func (e *Engine) showOldLine(s *session, spans []gui.Span, plain string, res *gtfparser.LineResult) {
	attrs := ""
	if res.NoHistory {
		attrs += "G"
	}
	if res.NoLog {
		attrs += "L"
	}
	e.show(s, gui.Line{Kind: gui.KindGame, Spans: spans, Replay: true})
	e.in.RecordWorldLineStyled(s.id(), plain, attrs, slices.Clone(spans))
	e.keepHistoryLine(s.id(), plain)
}

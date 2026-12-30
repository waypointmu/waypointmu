// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// attached.go: an attached world's packages and scripts run in this client (waypointmu
// docs/design/25-package-scope-activation.md 5.3, 05-forwarding.md "Attached worlds' scripts run
// on the display"). A relay holds the game connection; internal/attach wraps the window's head
// for a relay in a front/remote Local, whose Runner is an AttachedRunner: the relay's game lines,
// prompts and GMCP run here through the pipeline a direct connection runs (TF's triggers, then
// Lua's and JS's, Mudlet mode included), keyed by the world's relay identity "host:port @relay"
// (mpkg.RelayWorld). What the scripts send goes back over the link (AttachedLink, the Local):
// what the user typed always, automatic sends only from the session's primary display.
//
// Inside the engine an attached world is its key: its Lua state, JS realms, packages, window
// manager and widget trees. The window knows it by its tab, "@<relay>/<session>": layouts, trees
// and panel lists are renamed to the tab on their way out (attWin) and the window's clicks and
// panel moves back to the key (attKey). A reconnect (a new session, so a new tab) keeps the key
// and moves the world's windows to the new tab.

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/line"
	wsess "github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/tfe"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
)

// AttachedLink is how an attached world's scripts reach its relay: front/remote's Local (wrapped
// by internal/attach). Every call is on the engine's loop.
type AttachedLink interface {
	// Send is a script's send: an automatic one goes out only from the primary display.
	Send(world, text string) error
	// SendTyped is what the user typed, after the local aliases: it always goes out.
	SendTyped(world, text string) error
	// SendGMCP is a script's sendGMCP, under Send's rule.
	SendGMCP(world, pkg, data string) error
	// Typed runs fn as the handling of a line the user typed: sends inside it are the user's.
	Typed(world string, fn func())
	// Auto reports whether automatic sends of world go out from this display now.
	Auto(world string) bool
	// Capture is a quiet read on the world's session in the relay's engine (remote.Link.Capture over
	// SWP's capture.run): done gets the captured lines' text, on any goroutine.
	Capture(world string, cmds []string, o wsess.CaptureOptions, done func([]string, error))
	// Echoed says this display already showed text being sent (a Mudlet script's send, which
	// Mudlet echoes into the output): the relay's echo of it is not shown again.
	Echoed(world, text string)
}

// attSent is a Mudlet script's send while a line was handled.
type attSent struct {
	aw   *attWorld
	text string
}

// attWorld is one attached world.
type attWorld struct {
	key    string            // mpkg.RelayWorld
	relay  string            // the relay's name
	info   proto.SessionInfo // the session's latest state (name, host, port, ended)
	window string            // its tab, "@<relay>/<session>"
	link   AttachedLink
	open   bool               // its session is connected
	seen   bool               // a session state arrived
	gmcp   bool               // GMCP was resumed for it in e.gm
	tap    *devtools.RelayTap // what this client sees of it, for the Network panel (devtools.go)
	// the world's TF history (/recall): hSid is the relay session whose lines hLast is the newest
	// seq recorded of (a replay never records a line twice), recFirst the first seq recorded
	// before the client's kept history arrived
	hSid     string
	hLast    uint64
	recFirst uint64
	hSeeded  bool
}

// attState is the engine's attached worlds (loop-owned).
type attState struct {
	worlds map[string]*attWorld // key ->
	byWin  map[string]string    // tab -> key
	// tabs is every tab a world was ever shown under, to its key: choices written under an old
	// tab (a reconnect makes a new one) still read as the key's (activationKey)
	tabs map[string]string
	// show puts lines on an attached world's tab (the attach service's window); nil drops them
	show func(window string, spans []gui.Span)
	// showGame is show for lines in the game's own style (a /recall's lines), not as client text
	showGame func(window string, spans []gui.Span)
	// cur is the line an attached world's scripts are handling (Mudlet echoes sends into it, which
	// the cursor shows once its scripts are done); sent are the Mudlet scripts' sends meanwhile
	cur  *cursor
	sent []attSent
	// lastEcho is the text a script of a world showed last outside a line (Mudlet's echo of a send)
	lastEcho map[string]string
	typing   int  // inside the handling of a typed line: sends are the user's
	replay   bool // handling a replayed line: nothing is sent

	// the tabs whose panels this engine arranges, read off the loop (LocalWM)
	pubMu sync.Mutex
	pub   map[string]bool
}

// AttachedRunner runs one relay's attached worlds' scripts (front/remote LocalRunner and
// LocalSessions). Its methods run on the engine's loop (give Post to the Local).
type AttachedRunner struct {
	e      *Engine
	relay  string
	window func(rid string) string
	link   AttachedLink
}

var (
	_ remote.LocalRunner   = (*AttachedRunner)(nil)
	_ remote.LocalSessions = (*AttachedRunner)(nil)
)

// AttachedRunner returns the runner for a relay's attached worlds; window names the tab of one of
// the relay's sessions. SetLink gives it the link before the first delivery.
func (e *Engine) AttachedRunner(relay string, window func(rid string) string) *AttachedRunner {
	return &AttachedRunner{e: e, relay: relay, window: window}
}

// NAWSWidth is the width this display tells a relay's game for a window cols wide while it is in
// charge of the session: TinyFugue's rule on this client's own %wrap, %wrapsize and %emulation
// (gtfparser NAWSWidth). Safe on any goroutine (front/remote NAWSRule).
func (r *AttachedRunner) NAWSWidth(cols int) int { return r.e.attachedNAWS(cols) }

// OnNAWSChange calls f (on the engine's loop; it must not block) each time a change of %wrap,
// %wrapsize or %emulation moves that width.
func (r *AttachedRunner) OnNAWSChange(f func()) {
	r.e.naws.mu.Lock()
	r.e.naws.subs = append(r.e.naws.subs, f)
	r.e.naws.mu.Unlock()
}

// SetLink sets where the worlds' input goes (the Local).
func (r *AttachedRunner) SetLink(l AttachedLink) { r.link = l }

// Post runs f on the engine's loop, in order, without waiting (front/remote LocalConfig.Post).
func (e *Engine) Post(f func()) { e.post(f) }

// SetAttachedShow sets where lines of attached worlds that scripts write go: their tabs, which are
// the attach service's.
func (e *Engine) SetAttachedShow(f func(window string, spans []gui.Span)) {
	_ = e.Do(func() { e.att.show = f })
}

// SetAttachedShowGame sets where lines go that an attached tab shows in the game's output style
// (what /recall replays); without it they are shown as client text.
func (e *Engine) SetAttachedShowGame(f func(window string, spans []gui.Span)) {
	_ = e.Do(func() { e.att.showGame = f })
}

// AttachedWorld is the world key of an attached tab (false when its scripts do not run here).
func (e *Engine) AttachedWorld(window string) (string, bool) {
	var k string
	var ok bool
	_ = e.Do(func() { k, ok = e.att.byWin[window] })
	return k, ok
}

// LocalWM reports whether an attached tab's panels are this engine's: its scripts made a window
// manager (a Mudlet package's windows, a widget tree). The window then draws this engine's layout
// for the tab, and clicks and panel moves on it come here.
// It does not wait for the loop (the attach service asks from it).
func (e *Engine) LocalWM(window string) bool {
	e.att.pubMu.Lock()
	defer e.att.pubMu.Unlock()
	return e.att.pub[window]
}

// attPublish records which attached tabs have a window manager here (LocalWM). On the loop.
func (e *Engine) attPublish() {
	pub := map[string]bool{}
	if e.sc != nil {
		for k, aw := range e.att.worlds {
			if _, ok := e.sc.wms[k]; ok && aw.window != "" {
				pub[aw.window] = true
			}
		}
	}
	e.att.pubMu.Lock()
	e.att.pub = pub
	e.att.pubMu.Unlock()
}

// attWin is the window's session name for a world: an attached world's tab, else the world.
func (e *Engine) attWin(world string) string {
	if aw := e.att.worlds[world]; aw != nil && aw.window != "" {
		return aw.window
	}
	return world
}

// attKey is the world a window session names: an attached tab's world key, else the session.
func (e *Engine) attKey(session string) string {
	if k, ok := e.att.byWin[session]; ok {
		return k
	}
	return session
}

// activationKey is the key a world's package activation is kept under: an attached world's relay
// key ("host:port @relay", mpkg.RelayWorld) whether it is named by that, by its tab (current or an
// earlier session's) or by a saved world's name the relay holds the address of; any other name is
// its own key. A saved world that is also connected directly keeps its own activation (the
// by-address match applies only when no direct session has the name). mpkg.Options.WorldKey is the
// name-only part (key or tab: pure lookups); the Package Manager and the Widget Manager call
// this one with whatever name the window gave.
func (e *Engine) activationKey(name string) string {
	if name == "" {
		return name
	}
	v, ok := e.lookupWorld(name, false)
	switch {
	case !ok:
		return name
	case v.att != nil:
		return v.att.key
	}
	return v.direct.id()
}

// actWorld is activationKey for the window's calls (Package Manager, Widget Manager, /package):
// whatever name the window gave an attached world, what is read and written is its relay key's.
func (e *Engine) actWorld(name string) string {
	_ = e.Do(func() { name = e.activationKey(name) })
	return name
}

// attWorldKey maps an attached world's key or any tab it had to its key; other names are returned as
// they are.
func (e *Engine) attWorldKey(name string) string {
	if name == "" {
		return name
	}
	if aw := e.att.worlds[name]; aw != nil {
		return aw.key
	}
	if k, ok := e.att.tabs[name]; ok {
		return k
	}
	return name
}

// attached is the attached world named world ("": the world being processed), nil for others.
func (e *Engine) attached(world string) *attWorld {
	if world == "" {
		world = e.in.CurrentWorld()
	}
	if world == "" || e.att.worlds == nil {
		return nil
	}
	if aw := e.att.worlds[world]; aw != nil {
		return aw
	}
	if k, ok := e.att.byWin[world]; ok {
		return e.att.worlds[k]
	}
	return nil
}

// withAttached runs f with the interpreter acting for an attached world.
func (e *Engine) withAttached(world string, f func()) {
	old, oldx := e.in.CurrentWorld(), e.xworld
	e.in.SetWorld(world)
	e.xworld = world
	front := e.fg
	e.switches++
	defer func() {
		e.switches--
		e.restoreWorld(old, front)
		e.xworld = oldx
	}()
	f()
}

// ---- the relay's stream ----

// Session implements remote.LocalSessions: an attached world's session appeared, changed or
// ended; a reconnect's new session takes the world over (and its windows move to the new tab).
func (r *AttachedRunner) Session(world string, s proto.SessionInfo) {
	e := r.e
	if e.att.worlds == nil {
		e.att.worlds, e.att.byWin = map[string]*attWorld{}, map[string]string{}
	}
	aw := e.att.worlds[world]
	if aw == nil {
		aw = &attWorld{key: world}
		e.att.worlds[world] = aw
	}
	if s.State == proto.StateEnded && aw.window != "" && aw.window != r.window(s.ID) {
		return // an old session of the world ending: its newer one has it
	}
	moved := false
	if w := r.window(s.ID); w != aw.window {
		if aw.window != "" && e.att.byWin[aw.window] == world {
			delete(e.att.byWin, aw.window)
		}
		aw.window, moved = w, true
		e.att.byWin[w] = world
		if e.att.tabs == nil {
			e.att.tabs = map[string]string{}
		}
		e.att.tabs[w] = world
	}
	aw.link = r.link
	e.in.AddHistoryWorld(world) // its /recall history: the world has no TF world record
	aw.relay, aw.info = r.relay, s
	if aw.tap == nil || moved {
		aw.tap = e.dt.Relay(aw.window, r.relay)
	}
	defer r.gplusAttachedSession(world, s) // its screens, if the relay passes GMCP+ on
	was, first := aw.open, !aw.seen
	aw.open, aw.seen = s.State != proto.StateEnded, true
	if first || aw.open != was {
		aw.tap.Note(relayNote(r.relay, s))
	}
	e.attPublish()
	if moved {
		e.attMoved(world)
	}
	switch {
	case aw.open && first:
		// a world seen for the first time here: its packages start (the relay's session may have
		// been up for hours, so no connect event)
		e.packagesConnect(world)
	case aw.open && !was:
		e.packagesConnect(world)
		e.luaEvent(world, "connect", map[string]any{"world": world})
	case !aw.open && was:
		e.luaEvent(world, "disconnect", map[string]any{"world": world})
		e.gm.Disable(world)
		aw.gmcp = false
	}
	if aw.open { // the relay may have settled the game type: the widgets whose rules name it
		e.userWidgetsReconcile(world)
	}
}

// attMoved re-sends a world's windows under its (new) tab.
func (e *Engine) attMoved(world string) {
	if e.sc == nil {
		return
	}
	if _, ok := e.sc.wms[world]; !ok {
		return
	}
	e.postLayout(world)
	e.hub.PostTo(e.gh.ID(), e.modelReply())
}

// Line implements remote.LocalRunner: one game line or prompt of an attached world through TF's
// triggers, then Lua's and JS's, as processLine runs a direct connection's; what is left is what
// the tab shows. A replayed line runs Lua's display effects only.
func (r *AttachedRunner) Line(world string, l line.Line, live bool) []line.Line {
	e := r.e
	aw := e.attached(world)
	if aw == nil {
		return []line.Line{l}
	}
	if live && aw.tap != nil {
		aw.tap.Line(spansText(gui.SpansFrom(l.Spans)), l.Prompt)
	}
	if live && !l.Prompt {
		e.userWidgetTextFor(world, spansText(gui.SpansFrom(l.Spans))) // the widgets' text rules
	}
	if e.scriptsDisabled(world) {
		if !l.Prompt {
			e.attRecord(aw, l, gui.SpansFrom(l.Spans), "")
		}
		return []line.Line{l}
	}
	spans := gui.SpansFrom(l.Spans)
	if live {
		e.attHistory(world) // what was kept comes before what is happening
	}
	if !live {
		out := e.attReplay(world, l)
		for _, o := range out {
			if o.Origin == line.Game && !o.Prompt { // the relay's backlog is part of the world's history too
				e.attRecord(aw, o, gui.SpansFrom(o.Spans), "")
				e.keepHistoryLine(world, spansText(gui.SpansFrom(o.Spans)))
				e.attSettle(world)
			}
		}
		return out
	}
	plain := spansText(spans)
	var res *tfe.LineResult
	if l.Prompt {
		res = &tfe.LineResult{Line: tfe.AttrString{Text: plain}}
	} else {
		e.ctx.tf.Run(func() { // TF's stage in the TF context, as processLine's (contexts.go)
			e.withAttached(world, func() { res = e.in.ProcessText(tfe.LineInput{Text: plain, World: world}) })
		})
	}
	shown := e.overlay(spans, res)
	var sr lineResult
	e.withAttached(world, func() {
		if c, ok := e.ctx.cs.World(world); ok { // the scripts' stage in the world's context
			c.Run(func() { sr = e.attScriptLine(world, shown, res.Gag) })
			return
		}
		sr = e.attScriptLine(world, shown, res.Gag)
	})
	var out []line.Line
	if !sr.gag && !res.Gag {
		if sr.changed {
			shown = sr.spans
		}
		l.Spans = remote.SpansOf(protoSpans(shown))
		out = append(out, l)
		if !l.Prompt { // /recall and /log, as a direct connection's lines (processLine)
			attrs := ""
			if res.NoHistory {
				attrs += "G"
			}
			if res.NoLog {
				attrs += "L"
			}
			e.attRecord(aw, l, shown, attrs)
		}
	}
	for _, a := range sr.after {
		out = append(out, line.Line{Session: l.Session, Origin: line.Script, Time: l.Time, Spans: remote.SpansOf(a)})
	}
	return out
}

// attRecord keeps a game line of an attached world in its TF history (/recall, /recordline), with
// the colours it was shown in. A line of the relay session already recorded (a replay that
// overlaps what was seeded or recorded) is not kept twice.
func (e *Engine) attRecord(aw *attWorld, l line.Line, spans []gui.Span, attrs string) {
	if l.Seq > 0 {
		if l.Session != aw.hSid {
			aw.hSid, aw.hLast, aw.recFirst = l.Session, 0, 0
		}
		if l.Seq <= aw.hLast {
			return
		}
		aw.hLast = l.Seq
		if aw.recFirst == 0 {
			aw.recFirst = l.Seq
		}
	}
	e.in.RecordWorldLineAt(aw.key, spansText(spans), attrs, slices.Clone(spans), l.Time)
}

// SeedAttachedHistory gives an attached tab's world the lines this computer kept of it before this
// run (the attach service's spool): they become the start of its /recall history, before what the
// relay replays. sid is the relay session the lines with a seq belong to. Only the first seeding of
// a world counts; the lines of the session that were recorded already are not repeated.
func (e *Engine) SeedAttachedHistory(window, sid string, lines []gui.Line) {
	e.post(func() {
		k, ok := e.att.byWin[window]
		aw := e.att.worlds[k]
		if !ok || aw == nil || aw.hSeeded {
			return
		}
		aw.hSeeded = true
		var hl []HistLineSeed
		var last uint64
		for _, l := range lines {
			if l.Kind != gui.KindGame && l.Kind != gui.KindSystem {
				continue
			}
			if l.Seq > 0 && aw.recFirst > 0 && aw.hSid == sid && l.Seq >= aw.recFirst {
				continue // recorded from the relay already
			}
			if l.Seq > last {
				last = l.Seq
			}
			hl = append(hl, HistLineSeed{Spans: l.Spans, Ts: l.Ts})
		}
		e.in.SeedHistory(aw.key, histLines(hl))
		if aw.hSid == "" || aw.hSid == sid {
			aw.hSid, aw.hLast = sid, max(aw.hLast, last)
		}
	})
}

// HistLineSeed is a kept line of a world as the seeding is given it.
type HistLineSeed struct {
	Spans []gui.Span
	Ts    int64
}

func histLines(in []HistLineSeed) []tfe.HistLine {
	out := make([]tfe.HistLine, 0, len(in))
	for _, h := range in {
		var t time.Time
		if h.Ts > 0 {
			t = time.UnixMilli(h.Ts)
		}
		out = append(out, tfe.HistLine{Text: spansText(h.Spans), Time: t, Styled: slices.Clone(h.Spans)})
	}
	return out
}

// attScriptLine is scriptLine for an attached world, keeping the cursor where a Mudlet send's echo
// can be seen (luaHost.Send).
func (e *Engine) attScriptLine(world string, spans []gui.Span, tfGag bool) lineResult {
	if !e.scriptsActive(world) {
		return lineResult{}
	}
	text := spansText(spans)
	cur := &cursor{text: text, gag: tfGag, spans: spans}
	e.att.cur, e.att.sent = cur, nil
	defer func() { e.att.cur, e.att.sent = nil, nil }()
	e.sc.reg.DispatchLine(&trigger.Context{Session: world, World: world, Cursor: cur})
	for _, s := range e.att.sent {
		if e.attEchoedIn(cur, text, s.text) {
			s.aw.link.Echoed(s.aw.key, s.text)
		}
	}
	r := lineResult{gag: cur.gag && !tfGag, changed: cur.text != text || cur.styled, after: cur.after}
	if cur.styled {
		r.spans = cur.spans
	} else {
		r.spans = []gui.Span{{S: cur.text}}
	}
	return r
}

// attReplay is a replayed line (an attach's backlog, a resync): Lua runs it with its side
// effects off (gags, substitutions, Mudlet's console), as for a direct connection's replay.
func (e *Engine) attReplay(world string, l line.Line) []line.Line {
	if !e.luaActive(world) {
		return []line.Line{l}
	}
	rt, _ := e.sc.lua.Lookup(world)
	e.att.replay = true
	defer func() { e.att.replay = false }()
	res := rt.OnLine(world, proto.Line{Spans: remote.ProtoSpans(l.Spans), Prompt: l.Prompt, Gag: l.Gagged}, false)
	var out []line.Line
	if !res.Gag {
		l.Spans = remote.SpansOf(res.Spans)
		out = append(out, l)
	}
	for _, a := range res.After {
		out = append(out, line.Line{Session: l.Session, Origin: line.Script, Time: l.Time, Spans: remote.SpansOf(a)})
	}
	return out
}

// Data implements remote.LocalRunner: GMCP and MSDP of an attached world.
// Live GMCP updates the world's GMCP tree and events (JS's wpmu.gmcp) and TF's GMCP hook; Lua's
// gmcp event runs live or, replayed, with its side effects off.
func (r *AttachedRunner) Data(world string, msg any, live bool) {
	e := r.e
	aw := e.attached(world)
	if aw == nil {
		return
	}
	if live && aw.tap != nil {
		switch m := msg.(type) {
		case proto.GmcpMsg:
			aw.tap.GMCP(m.Package, m.Data)
		case proto.MsdpMsg:
			aw.tap.MSDP(m.Vars)
		}
	}
	if e.scriptsDisabled(world) {
		// the screens still hear the messages they wait for
		if m, ok := msg.(proto.GmcpMsg); ok && live {
			e.userWidgetSawName(world, m.Package) // the widgets' suggestions too
			if e.plus.open[world] != nil {
				_, _ = e.gm.Feed(world, []byte(m.Package+" "+string(m.Data)))
			}
		}
		return
	}
	switch m := msg.(type) {
	case proto.GmcpMsg:
		raw := string(m.Data)
		// the widgets' rules hear a replayed message too: a game held by the relay sent its
		// Room.Info before this client attached
		e.userWidgetSawName(world, m.Package)
		p := m.Package
		if raw != "" {
			p += " " + raw
		}
		if !aw.gmcp {
			aw.gmcp = true
			e.gm.Resume(world) // negotiated by the relay: nothing is sent
		}
		if live {
			e.attHistory(world)
			_, _ = e.gm.Feed(world, []byte(p))
			e.publishGMCP(world)
			e.withAttached(world, func() { e.in.FireHook("GMCP", p) })
		} else {
			// what the relay held before this client attached (an attach's backlog, a resync): the
			// packages' store takes it all, and listeners are given only what is state (the room,
			// the vitals), so that widgets draw the present; an old event raises nothing. Nothing
			// a listener sends goes out for it (attSend, replay), and TF's GMCP hook is not run
			state := isStateMessage(m.Package)
			if !state {
				e.gm.SetQuiet(world, true)
				e.attKeepOld(world, m.Package, m.Data)
			}
			e.att.replay = true
			_, _ = e.gm.Feed(world, []byte(p))
			e.att.replay = false
			e.gm.SetQuiet(world, false)
			e.publishGMCP(world)
			if !state {
				return
			}
		}
		if e.luaActive(world) {
			rt, _ := e.sc.lua.Lookup(world)
			g := proto.GmcpMsg{T: "gmcp", Session: world, Package: m.Package, Data: m.Data}
			if !live {
				e.att.replay = true
				defer func() { e.att.replay = false }()
			}
			rt.FireEventFor(world, "gmcp", g, live)
		}
	case proto.MsdpMsg:
		for k := range m.Vars {
			e.userWidgetSawName(world, k)
		}
		for k, v := range m.Vars {
			e.withAttached(world, func() {
				if !live {
					e.att.replay = true // the held state fills the store; nothing is sent or hooked
					defer func() { e.att.replay = false }()
					e.gm.FeedMSDP(world, k, v)
					return
				}
				e.gm.FeedMSDP(world, k, v) // wpmu.msdp
				e.in.FireHook("MSDP", k+"="+fmt.Sprint(v))
			})
		}
	}
}

// ---- what the user typed ----

// AttachedTyped runs a line typed in an attached tab here, as tf runs a line typed at its prompt:
// TF's commands (/def, /lua, /js...) and the local aliases act on this computer, and what is left
// to send goes to the relay as the user's input. It reports false when the tab's scripts do not
// run here (its game's address is not known): the caller sends the line to the relay as it is.
func (e *Engine) AttachedTyped(window, text string) bool {
	return e.attachedTyped(window, text, false)
}

// AttachedPlayer is AttachedTyped for a line that is the player's own (PlayerSend).
func (e *Engine) AttachedPlayer(window, text string) bool { return e.attachedTyped(window, text, true) }

func (e *Engine) attachedTyped(window, text string, byPlayer bool) bool {
	handled := false
	_ = e.Do(func() {
		k, ok := e.att.byWin[window]
		aw := e.att.worlds[k]
		if !ok || aw == nil || aw.link == nil {
			return
		}
		handled = true
		aw.link.Typed(k, func() {
			e.typedIn(window, func() { // its output, now or later, shows in its tab
				e.att.typing++
				defer func() { e.att.typing-- }()
				if strings.TrimSpace(text) == "" {
					_ = aw.link.SendTyped(k, text) // tf sends a blank line as it is
					return
				}
				e.withAttached(k, func() {
					if e.packageSlash(k, text) {
						return
					}
					e.keyboard(mine(text, byPlayer), func() {
						if e.in.Var("sub") == "off" {
							e.in.Exec(text)
						} else {
							e.in.ExecFull(text)
						}
					})
				})
			})
		})
	})
	return handled
}

// ---- sends ----

// attSend sends text to an attached world: through the send boundary (Lua's and JS's aliases)
// when aliases, then over the link as the user's input inside a typed line, else as a script's.
func (e *Engine) attSend(aw *attWorld, text string, aliases bool) bool {
	if aw.link == nil || !aw.open {
		return false
	}
	if aliases {
		var ok bool
		if text, ok = e.atSend(aw.key, text); !ok {
			return true
		}
	}
	if e.old() {
		return true // a replayed line's trigger: display effects only
	}
	if e.att.typing > 0 {
		return aw.link.SendTyped(aw.key, text) == nil
	}
	return aw.link.Send(aw.key, text) == nil
}

// attScriptSend is a Lua script's send to an attached world (no aliases again). Mudlet echoes a
// send into the output itself; the relay's echo of it is then not shown (AttachedLink.Echoed).
func (e *Engine) attScriptSend(aw *attWorld, text string) error {
	if aw.link == nil || !aw.open {
		return errNotConnected
	}
	if e.old() {
		return nil
	}
	if e.isMudlet(aw.key) && (e.att.typing > 0 || aw.link.Auto(aw.key)) {
		if e.att.cur != nil {
			// Mudlet's echo shows in the line once its scripts are done (attScriptLine)
			e.att.sent = append(e.att.sent, attSent{aw: aw, text: text})
		} else if last := e.att.lastEcho[aw.key]; strings.HasSuffix(strings.TrimRight(last, "\r\n "), strings.TrimSpace(text)) {
			aw.link.Echoed(aw.key, text) // echoed on its own line just before the send
		}
	}
	if e.att.typing > 0 {
		return aw.link.SendTyped(aw.key, text)
	}
	return aw.link.Send(aw.key, text)
}

// attEchoedIn reports whether Mudlet echoed a send into the line it was handling, or after it.
func (e *Engine) attEchoedIn(c *cursor, orig, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if strings.Count(c.text, text) > strings.Count(orig, text) {
		return true
	}
	for _, a := range c.after {
		var b strings.Builder
		for _, s := range a {
			b.WriteString(s.S)
		}
		if strings.Contains(b.String(), text) {
			return true
		}
	}
	return false
}

// ---- output ----

// attShow shows a line a script wrote on an attached world's tab (a newline starts another).
func (e *Engine) attShow(aw *attWorld, spans []proto.Span) {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.S)
	}
	if e.att.lastEcho == nil {
		e.att.lastEcho = map[string]string{}
	}
	e.att.lastEcho[aw.key] = b.String()
	if e.att.show == nil || aw.window == "" {
		return
	}
	for _, ln := range splitLines(spans) {
		e.att.show(aw.window, guiSpans(ln))
	}
}

// attShowText is attShow for client text (ANSI colours decoded).
func (e *Engine) attShowText(aw *attWorld, text string) {
	for ln := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		e.attShow(aw, protoSpans(ansiSpans(ln)))
	}
}

// splitLines splits styled text at its newlines.
func splitLines(spans []proto.Span) [][]proto.Span {
	var out [][]proto.Span
	var cur []proto.Span
	for _, sp := range spans {
		for {
			i := strings.IndexByte(sp.S, '\n')
			if i < 0 {
				break
			}
			if i > 0 {
				part := sp
				part.S = sp.S[:i]
				cur = append(cur, part)
			}
			out = append(out, cur)
			cur = nil
			sp.S = sp.S[i+1:]
		}
		if sp.S != "" {
			cur = append(cur, sp)
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// ---- the window's names ----

// attOutUpdate renames the sessions of a tree update for the window.
func (e *Engine) attOutUpdate(u ui.Update) ui.Update {
	if len(e.att.worlds) == 0 {
		return u
	}
	var ps []ui.Patch
	for i, p := range u.Patches {
		if w := e.attWin(p.Session); w != p.Session {
			if ps == nil {
				ps = slices.Clone(u.Patches)
			}
			ps[i].Session = w
		}
	}
	if ps != nil {
		u.Patches = ps
	}
	return u
}

// attOutSnapshot renames the sessions of a snapshot's trees for the window.
func (e *Engine) attOutSnapshot(s ui.Snapshot) ui.Snapshot {
	if len(e.att.worlds) == 0 {
		return s
	}
	trees := make([]ui.TreeSnapshot, len(s.Trees))
	for i, t := range s.Trees {
		t.Session = e.attWin(t.Session)
		trees[i] = t
	}
	s.Trees = trees
	return s
}

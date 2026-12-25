// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// local.go: an attached world's scripts run in the rendering client
// (docs/design/25-package-scope-activation.md 5.3). The relay holds the game connection and its
// scrollback; this computer keeps the world's script context (Lua state in the world's dialect,
// JS realm, packages, triggers, aliases, timers, GMCP/MSDP tables) and feeds it the relay's
// stream exactly as a direct connection feeds it the game:
//
//	relay --SWP/ext.head--> Link --Deliver--> Local --(scripts' loop)--> Runner.Line / Runner.Data
//	                                                                  \--> the front end's head
//	scripts' send / sendGMCP --> Local.Send / SendGMCP --> Link (the world's input on the relay)
//
// Game lines and prompts run through the local triggers; what they return (gagged, substituted,
// lines added after) is what this display shows: gags and substitutions are local display
// effects, the relay's scrollback keeps the game's text. Replayed lines (an attach's backlog,
// a resync) run for display effects only (live false), as a direct connection's replay does.
// Echoes and the relay's own notices are shown as they are.
//
// What the user typed always goes out. Automatic sends (triggers, timers, events: anything not
// inside Typed) go out only while this display holds the session's scripts focus (head.scripts,
// scripts.go: the takeover lock's holder, else the primary head); otherwise they are dropped and
// the display says so once per session, naming the display whose automatic sends do go out.
// Display-only work (gauges, maps, windows) runs on every display.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// LocalRunner is the rendering client's script pipeline for a world: the one a direct connection
// runs (the engine's trigger dispatch over TF, Lua and JS, then the display). Every call is on the
// loop that owns the scripts (LocalConfig.Post).
type LocalRunner interface {
	// Line runs one game line or prompt of world through its triggers and returns what to show in
	// its place: nothing when gagged, the line as scripts left it, then lines they added after it.
	// live is false for a replayed line: display effects only (no sends, no side effects).
	Line(world string, l line.Line, live bool) []line.Line
	// Data runs an out-of-band message of world, a proto.GmcpMsg or proto.MsdpMsg, through its
	// GMCP/MSDP tables and events; live as for Line.
	Data(world string, msg any, live bool)
}

// NAWSRule is what a LocalRunner may also implement: this display's own rule for the width a game is
// told (TinyFugue's %wrap/%wrapsize). With it the Link sends that width with every window size, so the
// relay tells the game this display's width while this display is in charge of the session.
type NAWSRule interface {
	// NAWSWidth is the width to tell the game for a window cols wide; any goroutine.
	NAWSWidth(cols int) int
	// OnNAWSChange calls f when the rule moved what NAWSWidth gives; f must not block.
	OnNAWSChange(f func())
}

// LocalSessions is what a LocalRunner may also implement to hear an attached world's session
// state (connected, ended, a reconnect under a new session id), for its connection events.
type LocalSessions interface {
	Session(world string, s proto.SessionInfo)
}

// LocalConfig configures a Local.
type LocalConfig struct {
	// Relay is the relay's name here: an attached world's key is "host:port @relay"
	// (mpkg.RelayWorld), its package activation and script context on this computer.
	Relay string
	// Sink is the front end's head: what it is delivered is what the display shows (required).
	Sink head.Head
	// Runner runs the scripts (required).
	Runner LocalRunner
	// Post runs f on the loop that owns the scripts, in the order posted, without waiting. nil runs
	// it at once on the link's goroutine (a caller whose Runner is safe there).
	Post func(f func())
	// WorldKey overrides the world key of a session ("" when the session has no local scripts).
	// Default: mpkg.RelayWorld(host, port, Relay), "" when the relay did not say the address.
	WorldKey func(s proto.SessionInfo) string
	// Now is the clock for notices (tests).
	Now func() time.Time
}

// LocalLink is what a Local sends through: *Link (an interface so a front end's tests can feed a
// Local without an engine).
type LocalLink interface {
	SendLine(session, text string)
	SendGMCP(session, pkg, data string) error
	ScriptFocus(session string) ScriptFocus
}

// Local feeds attached worlds' scripts from a Link and sends their input back over it. It is the
// Link's Sink (LinkConfig.Sink) and hands on to the front end's head what scripts leave to show.
type Local struct {
	cfg LocalConfig

	mu      sync.Mutex
	link    LocalLink
	world   map[string]string // session -> world key
	live    map[string]string // world key -> the session its input goes to
	noticed map[string]bool   // session -> the dropped-send notice was shown
	typed   int               // depth of Typed (on the scripts' loop)
}

// NewLocal returns a Local; give it to NewLink as Sink, then SetLink.
func NewLocal(cfg LocalConfig) *Local {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Local{cfg: cfg, world: map[string]string{}, live: map[string]string{}, noticed: map[string]bool{}}
}

// SetLink sets the link the worlds' input goes to.
func (x *Local) SetLink(l LocalLink) {
	x.mu.Lock()
	x.link = l
	x.mu.Unlock()
	// a runner with a width rule of its own (this display's %wrap) rules the width the relay tells the game
	if nl, ok := l.(interface{ SetNAWSRule(NAWSRule) }); ok {
		if r, ok := x.cfg.Runner.(NAWSRule); ok {
			nl.SetNAWSRule(r)
		}
	}
}

// ID implements head.Head (the front end's head's).
func (x *Local) ID() head.ID { return x.cfg.Sink.ID() }

// Kind implements head.Head.
func (x *Local) Kind() head.Kind { return x.cfg.Sink.Kind() }

// Close implements head.Head.
func (x *Local) Close(reason string) { x.cfg.Sink.Close(reason) }

// Deliver implements head.Head: the batch runs through the scripts on their loop and what they
// leave is delivered to the front end's head there, in order.
func (x *Local) Deliver(batch []head.Message) error {
	b := append([]head.Message(nil), batch...)
	x.post(func() {
		if out := x.run(b); len(out) > 0 {
			_ = x.cfg.Sink.Deliver(out)
		}
	})
	return nil
}

func (x *Local) post(f func()) {
	if x.cfg.Post != nil {
		x.cfg.Post(f)
		return
	}
	f()
}

// World is the world key of a session ("" and false when it has no local scripts).
func (x *Local) World(session string) (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	w, ok := x.world[session]
	return w, ok && w != ""
}

// Session is the session a world's input goes to now.
func (x *Local) Session(world string) (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	s, ok := x.live[world]
	return s, ok
}

func (x *Local) key(s proto.SessionInfo) string {
	if x.cfg.WorldKey != nil {
		return x.cfg.WorldKey(s)
	}
	if s.Host == "" || s.Port <= 0 {
		return ""
	}
	return mpkg.RelayWorld(s.Host, s.Port, x.cfg.Relay)
}

// run is Deliver on the scripts' loop.
func (x *Local) run(batch []head.Message) []head.Message {
	out := batch[:0:0]
	for _, m := range batch {
		switch p := m.Payload.(type) {
		case proto.SessionInfo:
			if m.Key == KeySession {
				x.sessionState(p)
			}
		case Removed:
			x.mu.Lock()
			if w := x.world[p.Session]; w != "" && x.live[w] == p.Session {
				delete(x.live, w)
			}
			delete(x.world, p.Session)
			delete(x.noticed, p.Session)
			x.mu.Unlock()
		case line.Line:
			if m.Class == head.Entry && p.Origin == line.Game {
				if w, ok := x.World(m.Session); ok {
					for i, l := range x.cfg.Runner.Line(w, p, m.Key != KeyReplay) {
						n := m
						if i > 0 {
							n.Seq = 0 // a line scripts added: shown here, not the relay's
						}
						n.Payload = l
						out = append(out, n)
					}
					continue
				}
			}
		case GPlusOpen:
			x.gplus(p.Session, func(g LocalGPlus, w string) { g.GPlusOpen(w) })
			continue
		case GPlusData:
			x.gplus(p.Session, func(g LocalGPlus, w string) { g.GPlusData(w, p.Pkg, p.Data) })
			continue
		case GPlusClose:
			x.gplus(p.Session, func(g LocalGPlus, w string) { g.GPlusClose(w, p.Reason) })
			continue
		case proto.GmcpMsg, proto.MsdpMsg:
			if g, ok := p.(proto.GmcpMsg); ok && strings.HasPrefix(g.Package, "GNext.") && x.GPlus() {
				break // this display's GNext comes over gplus alone
			}
			if m.Class == head.Entry {
				if w, ok := x.World(m.Session); ok {
					x.cfg.Runner.Data(w, p, m.Key != KeyReplay)
				}
			}
		}
		out = append(out, m)
	}
	return out
}

func (x *Local) sessionState(s proto.SessionInfo) {
	w := x.key(s)
	x.mu.Lock()
	x.world[s.ID] = w
	if w != "" && (s.State != proto.StateEnded || x.live[w] == "") {
		x.live[w] = s.ID // a reconnect's new session takes the world's input over
	}
	x.mu.Unlock()
	if ls, ok := x.cfg.Runner.(LocalSessions); ok && w != "" {
		ls.Session(w, s)
	}
}

// ---- GMCP+ (gplus.go) ----

// LocalGPlus is what a LocalRunner also implements to present an attached world's GMCP+ here
// (docs/design/05-forwarding.md, "GMCP+ through a relay"). Calls are on the scripts' loop.
type LocalGPlus interface {
	// GPlusOpen starts the world's GNext afresh: drop what was presented, attach, and wait for the
	// welcome that follows.
	GPlusOpen(world string)
	// GPlusData is one GNext or data message of the game.
	GPlusData(world, pkg string, data json.RawMessage)
	// GPlusClose ends it (the game's GMCP went, the link was lost, the display suspended).
	GPlusClose(world, reason string)
}

type gplusLink interface {
	Has(feature string) bool
	GPlusJoin(session string, caps mux.Caps)
	GPlusLeave(session string)
	GPlusSend(session, pkg string, data []byte) error
	GPlusFetch(ctx context.Context, session string, o gmcpkg.Offer) ([]byte, bool, error)
}

func (x *Local) gplusLink() gplusLink {
	x.mu.Lock()
	l := x.link
	x.mu.Unlock()
	g, _ := l.(gplusLink)
	return g
}

// gplus runs fn for the world a session's GMCP+ belongs to now.
func (x *Local) gplus(session string, fn func(g LocalGPlus, world string)) {
	g, ok := x.cfg.Runner.(LocalGPlus)
	if !ok {
		return
	}
	if w, ok := x.World(session); ok {
		if live, _ := x.Session(w); live == session {
			fn(g, w)
		}
	}
}

// GPlus reports whether the relay passes GMCP+ on (an older one does not: the world stays text).
func (x *Local) GPlus() bool {
	l := x.gplusLink()
	return l != nil && l.Has(FeatGPlus)
}

// GPlusJoin asks for a world's GMCP+, saying what this display draws.
func (x *Local) GPlusJoin(world string, caps mux.Caps) {
	if l, s := x.gplusLink(), ""; l != nil {
		if s, _ = x.Session(world); s != "" {
			l.GPlusJoin(s, caps)
		}
	}
}

// GPlusLeave stops presenting a world's GMCP+.
func (x *Local) GPlusLeave(world string) {
	if l := x.gplusLink(); l != nil {
		if s, ok := x.Session(world); ok {
			l.GPlusLeave(s)
		}
	}
}

// GPlusSend routes what the GMCP layer of this display sends for a world. handled is false for a
// message that is not GMCP+'s: it goes the ordinary way. The game's GNext entries in Core.Supports
// are the relay's to announce. A command goes out as a send does: the player's always, an
// automatic one only from the display holding the scripts focus.
func (x *Local) GPlusSend(world, pkg, data string) (handled bool, err error) {
	if !x.GPlus() {
		return false, nil
	}
	if strings.HasPrefix(pkg, "Core.Supports.") {
		var entries []string
		if json.Unmarshal([]byte(data), &entries) != nil || len(entries) == 0 {
			return false, nil
		}
		for _, e := range entries {
			if n, _, _ := strings.Cut(e, " "); n != "GNext" && !strings.HasPrefix(n, "GNext.") {
				return false, nil
			}
		}
		return true, nil
	}
	if !strings.HasPrefix(pkg, "GNext.") {
		return false, nil
	}
	s, l, typed, err := x.target(world)
	if err != nil {
		return true, err
	}
	g, ok := l.(gplusLink)
	if !ok {
		return false, nil
	}
	if pkg == "GNext.Cmd" && !typed && !l.ScriptFocus(s).Auto {
		x.allowAuto(s, l) // says why, once
		return true, errors.New("automatic commands go out from the session's primary display")
	}
	return true, g.GPlusSend(s, pkg, []byte(data))
}

// OfferFetch is how this display fetches an offered archive through the relay (for
// mpkg.Manager.OfferFetch), nil when it cannot. The result may be called off the loop.
func (x *Local) OfferFetch(world string) mpkg.RelayFetch {
	l := x.gplusLink()
	s, ok := x.Session(world)
	if l == nil || !ok || !l.Has(FeatGPlus) {
		return nil
	}
	return func(ctx context.Context, o gmcpkg.Offer) ([]byte, bool, error) { return l.GPlusFetch(ctx, s, o) }
}

// Typed runs fn as the handling of what the user typed in world (the local aliases over the typed
// line): sends from inside it are the user's and always go out. Call it on the scripts' loop.
func (x *Local) Typed(world string, fn func()) {
	x.mu.Lock()
	x.typed++
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		x.typed--
		x.mu.Unlock()
	}()
	fn()
}

// ErrNotAttached is the answer for a world that has no session on the link.
var ErrNotAttached = errors.New("this world is not attached here")

// target is world's session and the link, and whether a send now is the user's.
func (x *Local) target(world string) (string, LocalLink, bool, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	s, ok := x.live[world]
	if !ok || x.link == nil {
		return "", nil, false, ErrNotAttached
	}
	return s, x.link, x.typed > 0, nil
}

// Send is world's input from its scripts (lua.Host.Send and the like): to the relay, as the
// world's input; an automatic send (not inside Typed) only while this display holds the scripts
// focus, else it is dropped (nil error: scripts carry on, the display was told).
func (x *Local) Send(world, text string) error {
	s, l, typed, err := x.target(world)
	if err != nil {
		return err
	}
	if !typed && !x.allowAuto(s, l) {
		return nil
	}
	l.SendLine(s, text)
	return nil
}

// SendTyped sends what the user typed in world, after the local aliases left it: it always goes.
func (x *Local) SendTyped(world, text string) error {
	s, l, _, err := x.target(world)
	if err != nil {
		return err
	}
	l.SendLine(s, text)
	return nil
}

// SendGMCP is a script's sendGMCP for world, under Send's rule.
func (x *Local) SendGMCP(world, pkg, data string) error {
	s, l, typed, err := x.target(world)
	if err != nil {
		return err
	}
	if !typed && !x.allowAuto(s, l) {
		return nil
	}
	return l.SendGMCP(s, pkg, data)
}

// Auto reports whether automatic sends of world go out from this display now.
func (x *Local) Auto(world string) bool {
	s, l, _, err := x.target(world)
	return err == nil && l.ScriptFocus(s).Auto
}

// allowAuto checks the scripts focus; a refusal is told once per session.
func (x *Local) allowAuto(session string, l LocalLink) bool {
	f := l.ScriptFocus(session)
	if f.Auto {
		return true
	}
	x.mu.Lock()
	told := x.noticed[session]
	x.noticed[session] = true
	x.mu.Unlock()
	if !told {
		by := f.By
		if by == "" {
			by = "another display"
		}
		x.note(session, "automatic sends of this world's scripts (triggers, timers, events) go out from "+by+
			", the session's primary display; here they are not sent. What you type, click or submit in a window is sent.")
	}
	return false
}

// note shows one line on this display only.
func (x *Local) note(session, text string) {
	_ = x.cfg.Sink.Deliver([]head.Message{{Class: head.Ephemeral, Session: session,
		Payload: line.Line{Session: session, Origin: line.Script, Time: x.cfg.Now(), Spans: []line.Span{{Text: "% " + text}}}}})
}

var _ head.Head = (*Local)(nil)

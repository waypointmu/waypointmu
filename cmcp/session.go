// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/itsnotyoutoday/cmcp/sdks/go/fetch"
	"github.com/itsnotyoutoday/cmcp/sdks/go/frame"
	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
	"github.com/itsnotyoutoday/cmcp/sdks/go/pack"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
	"github.com/itsnotyoutoday/cmcp/sdks/go/theme"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Options configure one connection's core.
type Options struct {
	World string // the world (session) name: events and the "cmcp" data root are keyed by it
	Host  string // the game host: the cache, consent and signer pins are per host

	// Config is what this client announces in Cobra.Hello (the front end's render class, surfaces,
	// widgets, themes, limits). Packs.Cache is filled from the store when nil.
	Config sdk.Config
	Store  *Store // nil = a store in memory

	// Send writes one GMCP message to the game (the gmcp layer, or the host's own writer). A
	// json.RawMessage payload goes out as is.
	Send func(pkg string, payload any) error

	Now   func() time.Time // the clock (default time.Now)
	Loop  *core.Loop       // downloads post their results here (unless Async is set)
	Src   core.Source
	Async func(work func(context.Context) ([]byte, error), done func([]byte, error)) // runs a download off the loop; nil = core.Async on Loop

	Consent func() string                    // pack consent: always (default), ask, never
	Policy  func(a *msg.Assets) fetch.Policy // the origin policy of downloads; nil = DefaultPolicy(Host, a, PolicyOptions{})
	Wait    func() time.Duration             // how long a silent game gets to answer CMCP 2 (default Config.CmcpWait, else 3 s)

	// Trees receives every applied document as the "cmcp" data root of World, so widget bindings
	// and CMCP expressions read current data without a script call. nil = none.
	Trees *ui.Trees
}

// DataOwner owns the "cmcp" data root the core publishes.
const DataOwner ui.Owner = "engine:cmcp"

// Session is the CMCP core of one connection. It embeds the SDK's session client, so a front end
// reads the interpreted state (UI, Notice, Ambient, Shake, the screen menu) and makes the player's
// requests (Command, ShowScreen, CloseContext) through it; everything that reaches the wire goes
// through Pump, which this type calls itself after each message, tick and transfer.
type Session struct {
	*sdk.Client
	o      Options
	store  *Store
	jobs   map[string]*Job        // packs wanted, by sha256
	packs  map[string]*pack.Pack  // layout packs verified, validated and consented, by id
	texts  map[string][]byte      // their bytes (and theme packs'), by id, for scripts
	themes map[string]*theme.Pack // theme packs verified, by id
	reg    *theme.Registry
	asked  map[string]bool // theme ids asked for

	listeners []listener
	nextL     int
	replies   map[uint32]func(sdk.CmdResult)

	waitFrom time.Time // cmcp_wait: when CMCP was offered and nothing has answered yet
	textNote bool      // the text-mode notice was given for this connection
	closed   bool
}

// Job is one pack a connection wants.
type Job struct {
	Ref    msg.PackRef
	State  string // asking | fetching | ready | refused | failed
	Why    string
	Ship   string // the ship whose announcement asked for it (a question outlives neither)
	inline *fetch.Inline
}

// New makes a connection's core. It holds the definitions cached for the host, so a matching
// announcement applies them without a transfer.
func New(o Options) *Session {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Store == nil {
		o.Store = NewStore("")
	}
	if o.Config.Packs != nil && o.Config.Packs.Cache == nil {
		p := *o.Config.Packs
		p.Cache = o.Store.CachedPacks(o.Host)
		o.Config.Packs = &p
	}
	s := &Session{Client: sdk.NewClient(o.Config), o: o, store: o.Store, jobs: map[string]*Job{}, packs: map[string]*pack.Pack{},
		texts: map[string][]byte{}, themes: map[string]*theme.Pack{}, reg: theme.NewRegistry(theme.ClassCell), asked: map[string]bool{},
		replies: map[uint32]func(sdk.CmdResult){}}
	if o.Config.Render != nil && o.Config.Render.Kind != "" && o.Config.Render.Kind != "cell" {
		s.reg = theme.NewRegistry(o.Config.Render.Kind)
	}
	s.holdCachedDefs()
	return s
}

// Now is the core's clock.
func (s *Session) Now() time.Time { return s.o.Now() }

// ---- events ----

// Kind is what an Event reports.
type Kind int

const (
	Changed      Kind = iota // the state changed: redraw
	Note                     // a note of the session (Note), after the core handled its own part
	Sound                    // sound requests (Sounds), already checked
	TextMode                 // CMCP is not in use on this connection; Text says why (once per connection)
	PackAccepted             // a pack is taken under consent "always" (Job)
	PackAsk                  // a pack waits for the player's answer (Job)
	Debug                    // a diagnostic line (Text)
	Data                     // documents changed (Pkgs; the "cmcp" data root is current)
	Echo                     // the typed form of a command a script sent (Text), to show as a client line (spec 4.5)
)

// Event is one notification to the host and to scripts.
type Event struct {
	Kind   Kind
	Note   sdk.Note
	Sounds []sdk.SoundRequest
	Text   string
	Job    *Job
	Pkgs   []string
}

type listener struct {
	id int
	fn func(Event)
}

// Listen calls fn for every event, in the order listeners were added. The returned func removes it.
func (s *Session) Listen(fn func(Event)) (cancel func()) {
	s.nextL++
	id := s.nextL
	s.listeners = append(s.listeners, listener{id, fn})
	return func() {
		for i, l := range s.listeners {
			if l.id == id {
				s.listeners = append(s.listeners[:i:i], s.listeners[i+1:]...)
				return
			}
		}
	}
}

func (s *Session) emit(e Event) {
	for _, l := range append([]listener(nil), s.listeners...) {
		l.fn(e)
	}
}

func (s *Session) debugf(f string, a ...any) { s.emit(Event{Kind: Debug, Text: fmt.Sprintf(f, a...)}) }

// ---- the wire ----

// Option follows telnet option 201 (GMCP) on the connection.
func (s *Session) Option(on bool) {
	now := s.o.Now()
	if on {
		s.waitFrom = now
		s.TelnetEvent(sdk.WillGMCP, now)
	} else {
		s.TelnetEvent(sdk.DontGMCP, now)
	}
	s.Pump()
}

// Feed takes one GMCP message from the game (every message: the core keeps what is CMCP's).
func (s *Session) Feed(pkg string, raw json.RawMessage) {
	if s.closed {
		return
	}
	f := frame.Frame{Package: pkg}
	if len(raw) > 0 {
		f.Payload = raw
	}
	if f.Package == msg.PkgPackData || f.Package == msg.PkgPackFail {
		s.packFrame(f)
		return
	}
	s.Receive(s.o.Now(), f)
	s.Pump()
	s.ensurePacks()
	s.defPacks()
}

// Tick drives the timers: resync retries, command timeouts and the cmcp_wait silence check. Call
// it a few times a second.
func (s *Session) Tick() {
	now := s.o.Now()
	s.Client.Tick(now)
	s.silence(now)
	s.Pump()
}

// Close ends the core (the connection closed or CMCP was switched off): pending replies fail.
func (s *Session) Close() {
	if s.closed {
		return
	}
	s.closed = true
	for id, fn := range s.replies {
		delete(s.replies, id)
		fn(sdk.CmdResult{ID: id, Err: "closed"})
	}
}

// Off is /cmcp off on a live connection: CMCP is declined from now on.
func (s *Session) Off() {
	s.Disable(s.o.Now())
	s.Pump()
}

// Pump moves what the session produced to the game, the host and scripts.
func (s *Session) Pump() {
	out := s.Drain()
	for _, f := range out.Frames {
		if s.o.Send == nil {
			break
		}
		if err := s.o.Send(f.Package, f.Payload); err != nil {
			s.debugf("send %s: %v", f.Package, err)
		}
	}
	var data []string
	for _, n := range out.Notes {
		s.note(n)
		if n.Kind == sdk.NoteData || n.Kind == sdk.NoteReset {
			data = append(data, n.Pkg)
		}
	}
	if len(out.Sounds) > 0 {
		s.emit(Event{Kind: Sound, Sounds: out.Sounds})
	}
	if len(data) > 0 {
		s.publish()
		s.emit(Event{Kind: Data, Pkgs: data})
	}
	if !out.Empty() {
		s.emit(Event{Kind: Changed})
	}
}

// SetTrees sets (or changes) where the "cmcp" data root goes, and publishes the documents there.
func (s *Session) SetTrees(t *ui.Trees) {
	s.o.Trees = t
	s.publish()
}

// publish puts the documents in the "cmcp" data root.
func (s *Session) publish() {
	if s.o.Trees == nil {
		return
	}
	docs := s.UI().Docs
	if docs == nil {
		docs = map[string]any{}
	}
	if err := s.o.Trees.SetData(DataOwner, s.o.World, "cmcp", docs); err != nil {
		s.debugf("data root: %v", err)
	}
}

// note does the core's part of a session note, then tells the listeners.
func (s *Session) note(n sdk.Note) {
	switch n.Kind {
	case sdk.NoteReply, sdk.NoteCmdTimeout:
		if n.Result != nil {
			if fn := s.replies[n.Result.ID]; fn != nil {
				delete(s.replies, n.Result.ID)
				fn(*n.Result)
			}
		}
	case sdk.NotePackWanted:
		if n.PackRef != nil {
			s.packWanted(*n.PackRef)
		}
	case sdk.NoteBye:
		// spec 20.2.2: every negotiation outcome is visible
		s.textMode(ByeNotice(n.Text))
	case sdk.NoteDefFetch:
		if n.Blob != nil {
			s.defFetch(*n.Blob)
		}
	case sdk.NoteDefApplied:
		s.defApplied(n)
	case sdk.NoteDefRejected:
		s.textMode(DefRejectedNotice(n.Text))
	}
	s.emit(Event{Kind: Note, Note: n})
}

// textMode tells the host once per connection that CMCP is not in use: the game stays a plain text
// session and the connection is never touched.
func (s *Session) textMode(why string) {
	if s.textNote {
		return
	}
	s.textNote = true
	s.debugf("text mode: %s", why)
	s.emit(Event{Kind: TextMode, Text: why})
}

func (s *Session) wait() time.Duration {
	if s.o.Wait != nil {
		return s.o.Wait()
	}
	if s.o.Config.CmcpWait > 0 {
		return s.o.Config.CmcpWait
	}
	return 3 * time.Second
}

// silence checks the cmcp_wait timer: GMCP is on, CMCP was offered and nothing came back (a v1-only
// server never answers "Cobra 2").
func (s *Session) silence(now time.Time) {
	if s.textNote || s.waitFrom.IsZero() {
		return
	}
	if u := s.UI(); u.Server != nil || u.State != sdk.StateDeclared {
		s.waitFrom = time.Time{} // answered (or closed): the timer is done
		return
	}
	if now.Sub(s.waitFrom) >= s.wait() {
		s.waitFrom = time.Time{}
		s.textMode("this game does not answer CMCP 2 (it may speak CMCP 1 only): text mode")
	}
}

// ---- commands ----

// Cmd sends a catalogue verb and calls done with its reply (or the timeout, or "closed"). The verb,
// its arguments and the rate are checked first; a refusal returns the error and never calls done.
// text is the verb's typed form a pack may give ("" uses the verb's own template).
func (s *Session) Cmd(name string, args map[string]any, text string, done func(sdk.CmdResult)) (sdk.Ticket, error) {
	if s.closed {
		return sdk.Ticket{}, sdk.ErrNotReady
	}
	var t sdk.Ticket
	var err error
	if text != "" {
		t, err = s.CommandWith(s.o.Now(), name, args, text)
	} else {
		t, err = s.Command(s.o.Now(), name, args)
	}
	if err != nil {
		return t, err
	}
	if done != nil && t.ID != 0 {
		s.replies[t.ID] = done
	}
	if t.Mutating && t.Echo != "" {
		s.emit(Event{Kind: Echo, Text: t.Echo})
	}
	s.Pump()
	return t, nil
}

// ---- notices of negotiation outcomes ----

// ByeNotice is the player-facing line for a Cobra.Bye reason (spec 20.2.2, 20.3.4).
func ByeNotice(reason string) string {
	switch reason {
	case msg.ByeNoCommonVersion:
		return "this game speaks CMCP 1 only: text mode"
	case msg.ByeProtocolError:
		return "the game and this client disagree about the protocol: text mode"
	}
	if reason == "" {
		return "the game ended CMCP: text mode"
	}
	return "the game ended CMCP (" + reason + "): text mode"
}

// DefRejectedNotice is the line for a definition the client cannot use (spec 20.3.4).
func DefRejectedNotice(why string) string {
	switch why {
	case "format":
		return "this game needs a newer client: text mode"
	case "hash":
		return "the game's definition failed its hash check: text mode"
	case "fetch":
		return "the game's definition could not be fetched: text mode"
	}
	return "the game's definition is not usable (" + why + "): text mode"
}

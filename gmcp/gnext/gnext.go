// SPDX-License-Identifier: GPL-3.0-or-later

// Package gnext is the GNext protocol core of GMCP+ (SPEC.2.PROTOCOL.md sections 2.2 to 2.4): the
// handshake, subscriptions and sessions, data with merge patches and optional integrity, listening
// for messages by name, Player.Place as a data package, and commands.
//
// A Client runs on one gmcp.State. Attach announces the GNext features and claims the GNext.*
// namespace for a session; each subscribed data package is claimed for that session as it is
// subscribed, so messages reach the Client through gmcp.State.Feed with no change to the gmcp
// routing. Claims are per session.
//
// The Client holds no locks and does no I/O of its own. Every method runs on the engine loop. Tick
// must be called from the loop: it sends the resyncs that the one-per-second rule deferred, and it
// expires commands that got no reply within the timeout.
package gnext

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
)

// Revision is the newest revision of the GMCP+ specification this client follows (SPEC.md 1.3):
// what it announces as "GNext <revision>" (SPEC.2 section 2.2.1).
const Revision = 1

// Marker is the Core.Supports name that announces GMCP+.
const Marker = "GNext"

// Wire constants.
const (
	DefaultMaxBody    = 16384 // the body size when none is announced (SPEC.2 section 2.1.2)
	MinRateMS         = 100   // rate_ms bounds (SPEC.2 section 2.3.1)
	MaxRateMS         = 60000
	ResyncInterval    = time.Second      // one resync per package per second (SPEC.2 section 2.3.2)
	DefaultCmdTimeout = 30 * time.Second // SPEC.2 section 2.4.1: the default when "timeout" is omitted

	maxSafeInt = 1<<53 - 1 // q must stay below 2^53 (SPEC.2 section 2.3.2.1)
	maxEpoch   = 1<<21 - 1 // epoch must be below 2^21
	maxSeq     = 1<<32 - 1 // seq runs from 1 to 2^32 - 1
	maxCmdID   = 1<<32 - 1 // command ids are 1 to 4 294 967 295 (SPEC.2 section 2.4.1)

	// PlacePkg is the data package that carries the player's places (SPEC.2 section 2.3.5).
	PlacePkg = "Player.Place"

	claimRoot = "GNext"
	owner     = "gnext"
)

// Code is a protocol reason code from SPEC.2 Appendix D. Local refusals use the same codes as the
// server, so a caller handles one set of errors.
type Code string

// Error implements error.
func (c Code) Error() string { return string(c) }

// Codes refused locally before anything is sent, or sent back by the server in GNext.Subscribed or
// GNext.Cmd.Reply.
const (
	CodeNotSubscribable Code = "not_subscribable"
	CodeTooManySubs     Code = "too_many_subs"
	CodeNoSuchPackage   Code = "no_such_package"
	CodeUnknownCmd      Code = "unknown_cmd"
	CodeBadArgs         Code = "bad_args"
)

// Errors that are not protocol codes.
var (
	ErrNotAttached     = errors.New("gnext: session is not attached")
	ErrNotWelcomed     = errors.New("gnext: no GNext.Core.Welcome on this session yet")
	ErrBadPackage      = errors.New("gnext: bad package name")
	ErrBadRate         = errors.New("gnext: rate_ms must be from 100 to 60000")
	ErrBadArgs         = errors.New("gnext: subscription args are not valid JSON")
	ErrNotSubscribable = errors.New("gnext: Player.Place is pushed by the server and cannot be subscribed to")
	ErrArgsTooBig      = errors.New("gnext: the command args are over 4096 bytes")
	ErrTooLarge        = errors.New("gnext: body is larger than the server's max_body")
	ErrBadClass        = errors.New("gnext: unknown presentation class")
	ErrServerLacks     = errors.New("gnext: the server named this part of the standard unsupported")
	ErrTimeout         = errors.New("gnext: no reply to the command before the timeout")
	ErrSessionReset    = errors.New("gnext: the session ended before the reply")
)

// Options configure a Client.
type Options struct {
	Clock      core.Clock // nil: core.RealClock{}
	Classes    []string   // presentation classes sent in GNext.Core.Client (default ["text"])
	Widgets    []string   // optional widgets the client implements (core widgets are never listed)
	MaxBody    int        // announced in GNext.Core.Client when not the default; 0 means the default
	Layout     bool       // retained for callers; GNext.Layout is a core part and is never named unsupported (ADR 0017)
	Integrity  bool       // advertise GNext.Integrity 1 (SPEC.2 section 2.3.2.1)
	Packages   bool       // retained for callers; GNext.Package is a core part and is never named unsupported (ADR 0017)
	Upload     bool       // the client has GNext.Package.Upload
	Frames     bool       // the client has GNext.Frame (windows)
	Sound      bool       // the client has GNext.Sound
	CmdTimeout time.Duration
	// Show receives the "notice" words of an event of a welcomed session, which a client may show
	// (SPEC.2 section 2.3.4).
	Show func(session, notice string)
	// OnError receives inbound messages the client dropped as malformed, and local faults.
	OnError func(session string, err error)
}

// Client is the GNext protocol state of every session on one gmcp.State.
type Client struct {
	g        *gmcp.State
	o        Options
	sess     map[string]*session
	nextHook uint64
	local    LocalData
}

// LocalData is the client-local data of GMCP+ packages (SPEC.3 section 3.2.20), which scripts
// read and publish through the gnext object. The presentation layer provides it.
type LocalData interface {
	// Publish replaces the local data package name of pkg (gnext.publish).
	Publish(session, pkg, name string, doc any) error
	// Local reads a local data package of pkg; ok is false when name is not one.
	Local(session, pkg, name string) (doc any, ok bool)
	// OnLocal calls fn after it changes.
	OnLocal(session, pkg, name string, fn func(doc any)) (cancel func())
}

// TextportControl is optionally provided by LocalData: the presentation raises and lowers the
// player's real text pane for a package's script (gnext.textport; SPEC.3 3.2.13 rule 4). action
// is "expand", "shrink", "toggle" or "" to ask; the result is whether the pane is raised.
type TextportControl interface {
	Textport(session, pkg, action string) (bool, error)
}

// LocalScreens is optionally provided by LocalData: a package puts up its own screens while no game
// drives the presentation (gnext.present). places are what a game would send as Player.Place; none takes
// them down again. The result is whether the package drives now.
type LocalScreens interface {
	Present(session, pkg string, places []Place) (bool, error)
}

// ScreenVisibility is optionally provided by LocalData: whether the player sees the session's screen or
// widgets now (gnext.shown). False when they are hidden, and when no window has said.
type ScreenVisibility interface {
	ScreenShown(session string) bool
}

// Visibility is what of a session's presentation the player has in view (gnext.visible): what a script
// publishes is only worth building for that.
type Visibility struct {
	// Shown is false only while a window says the screen is hidden; true when no window has said.
	Shown bool
	// Screens names the views presented now, Widgets the ids of the widgets drawn now.
	Screens, Widgets []string
	// Reads lists, by data package, the paths that those screens and widgets bind. "" is the whole
	// package.
	Reads map[string][]string
}

// Doc is the visibility as a script gets it.
func (v Visibility) Doc() map[string]any {
	list := func(s []string) []any {
		out := make([]any, len(s))
		for i, x := range s {
			out[i] = x
		}
		return out
	}
	reads := map[string]any{}
	for pkg, paths := range v.Reads {
		reads[pkg] = list(paths)
	}
	return map[string]any{"shown": v.Shown, "screens": list(v.Screens), "widgets": list(v.Widgets), "reads": reads}
}

// VisibilitySource is optionally provided by LocalData (gnext.visible, gnext.on("visible")).
type VisibilitySource interface {
	// Visible is what is in view on a session now; ok is false when nothing can tell (no
	// presentation yet), and a script then builds everything.
	Visible(session string) (v Visibility, ok bool)
	// OnVisible calls fn when that changes, before the front end is given the screens that show
	// it, so that what fn publishes is what is drawn.
	OnVisible(session string, fn func(Visibility)) (cancel func())
}

// SetLocal gives the script contract its local data.
func (c *Client) SetLocal(l LocalData) { c.local = l }

// Local returns what SetLocal gave, or nil.
func (c *Client) Local() LocalData { return c.local }

// OnWelcome calls fn with every GNext.Core.Welcome of a session.
func (c *Client) OnWelcome(session string, fn func(Welcome)) (cancel func()) {
	s := c.get(session)
	id := c.addHook()
	s.welcomeFns = append(s.welcomeFns, hook[Welcome]{id: id, fn: fn})
	return func() { s.welcomeFns = removeHook(s.welcomeFns, id) }
}

// askAgain is when, after the greeting, one with no welcome is repeated: a game that accepted the
// connection before it could read (a server still starting) lost the first one and would stay
// plain text for good.
var askAgain = []time.Duration{2 * time.Second, 6 * time.Second, 20 * time.Second, time.Minute}

// silentAfter is the repeat at which OnSilent is told.
const silentAfter = 3

// OnSilent calls fn when a session's greeting has gone unanswered long enough to tell the player.
// A game without GNext is silent too.
func (c *Client) OnSilent(session string, fn func()) (cancel func()) {
	s := c.get(session)
	id := c.addHook()
	s.silentFns = append(s.silentFns, hook[struct{}]{id: id, fn: func(struct{}) { fn() }})
	return func() { s.silentFns = removeHook(s.silentFns, id) }
}

// Renew greets the game again and asks it for a new GNext session: for a connection carried
// across a restart of the client, whose game still holds the old process's session and answers
// nothing to the same features. Call it after Attach, with GMCP on.
func (c *Client) Renew(session string) error {
	if _, err := c.live(session); err != nil {
		return err
	}
	return c.g.Announce(session, Marker)
}

// greetAgain is Tick's part for a session whose greeting no welcome answered.
func (c *Client) greetAgain(name string, s *session, now time.Time) {
	if s.release == nil || s.welcome != nil || !c.g.Announced(name) {
		return
	}
	if s.since.IsZero() {
		s.since = now
		return
	}
	if s.asked >= len(askAgain) || now.Sub(s.since) < askAgain[s.asked] {
		return
	}
	s.asked++
	if err := c.Renew(name); err != nil {
		c.fail(name, err)
	}
	if s.asked == silentAfter {
		for _, h := range slices.Clone(s.silentFns) {
			h.fn(struct{}{})
		}
	}
}

// OnMessage calls fn for the GNext messages named name that the protocol core does not handle
// itself, such as "GNext.Package.Offer".
func (c *Client) OnMessage(session, name string, fn func(json.RawMessage)) (cancel func()) {
	s := c.get(session)
	id := c.addHook()
	key := strings.ToLower(name)
	if s.msgFns == nil {
		s.msgFns = map[string][]hook[json.RawMessage]{}
	}
	s.msgFns[key] = append(s.msgFns[key], hook[json.RawMessage]{id: id, fn: fn})
	return func() { s.msgFns[key] = removeHook(s.msgFns[key], id) }
}

// Send sends a GNext message of a welcomed session, within the server's max_body.
func (c *Client) Send(session, name string, v any) error {
	s, err := c.live(session)
	if err != nil {
		return err
	}
	if s.welcome == nil {
		return ErrNotWelcomed
	}
	if part := PartOf(name); part != "" && c.ServerLacks(session, part) {
		return fmt.Errorf("%w: %s", ErrServerLacks, part)
	}
	return c.sendJSON(session, s, name, v)
}

// New returns a Client on g. It announces nothing and claims nothing until Attach.
func New(g *gmcp.State, o Options) *Client {
	if o.Clock == nil {
		o.Clock = core.RealClock{}
	}
	if len(o.Classes) == 0 {
		o.Classes = []string{"text"}
	}
	if o.CmdTimeout <= 0 {
		o.CmdTimeout = DefaultCmdTimeout
	}
	c := &Client{g: g, o: o, sess: map[string]*session{}}
	g.Observe(c.heard)
	return c
}

// hook is one registered listener; id lets its cancel function find it.
type hook[T any] struct {
	id uint64
	fn func(T)
}

// session is the GNext state of one connection (SPEC.2 section 2.3.1: a session owns its subscriptions).
type session struct {
	name     string // its key in Client.sess; the claim handlers read it, so Rename moves them
	features []string
	release  func() // the GNext.* claim; nil until Attach

	welcome *Welcome
	active  map[string]SubEntry // the set the last GNext.Subscribed confirmed
	pending map[string]bool     // requested, not yet answered
	wanted  map[string]SubReq   // what the player's code asked for; restored on a fresh session
	claims  map[string]func()   // per-package claims, by package name
	docs    map[string]*doc

	gmcpFns []gmcpHook
	data    map[string][]hook[any] // by package
	subFns  []hook[[]SubEntry]

	parts     map[string]bool   // parts switched on or off for this session (SetPart)
	listening []string          // what SetListen was given: the names the running packages listen for
	told      []string          // the names held in Core.Supports, or last told to a relay: listening and the ordinary packages
	relayed   bool              // the session's Core.Supports is a relay's (SetListen)
	ordinary  map[string]string // the ordinary packages read on this session, by lower case name

	welcomeFns []hook[Welcome]
	silentFns  []hook[struct{}]
	since      time.Time // when Tick first saw the greeting go unanswered
	asked      int       // greetings sent again since
	msgFns     map[string][]hook[json.RawMessage]

	cmds      map[uint32]*pendingCmd
	nextID    uint32
	epoch     uint64 // the epoch of the last integrity message applied on this session
	haveEpoch bool
}

// ScriptError reports a callback's error of package pkg on session as GNext.Support.Report with the
// script_error reason, at most once per callback per minute (gmcp.State.ScriptError). callback is the
// realm's key for the callback. The realms call it; the error itself is logged by the realm.
func (c *Client) ScriptError(session, pkg, callback string, now time.Time) (bool, error) {
	return c.g.ScriptError(session, pkg, callback, now)
}

// Attach announces the GNext features on a session and claims GNext.* for it. Call it before the
// session's GMCP is enabled, or after: gmcp sends Core.Supports.Add when it is on.
func (c *Client) Attach(session string) error {
	s := c.get(session)
	if s.release != nil {
		return nil
	}
	for _, cl := range c.o.Classes {
		if !slices.Contains([]string{"graphical", "cell", "text"}, cl) {
			return fmt.Errorf("%w: %q", ErrBadClass, cl)
		}
	}
	// GNext means the whole standard; the parts a client lacks are named in GNext.Core.Client
	// (SPEC.2 section 2.2.1). Integrity is the one optional feature listed.
	feats := []string{Marker + " " + strconv.Itoa(Revision)}
	if c.o.Integrity {
		feats = append(feats, "GNext.Integrity 1")
	}
	if err := c.g.AddSupportsAs(session, owner, feats...); err != nil {
		return err
	}
	rel, err := c.g.ClaimSession(session, claimRoot, func(m gmcp.Message) { c.dispatch(s.name, m) })
	if err != nil {
		_ = c.g.RemoveSupportsAs(session, owner, feats...)
		return err
	}
	s.features, s.release = feats, rel
	// Player.Place is pushed, never subscribed: its messages are routed from the start (SPEC.2 section 2.3.5)
	if err := c.claim(session, s, PlacePkg); err != nil {
		rel()
		s.release = nil
		return err
	}
	return nil
}

// Detach ends the GNext state of a session: it ends the session (Reset), releases its claims and
// withdraws the features. Listeners and wanted subscriptions go with it.
func (c *Client) Detach(session string) {
	s := c.sess[session]
	if s == nil {
		return
	}
	c.Reset(session)
	s.unclaim(PlacePkg)
	if s.release != nil {
		s.release()
		_ = c.g.RemoveSupportsAs(session, owner, s.features...)
	}
	clear(s.ordinary)
	_ = c.syncListen(session, s)
	delete(c.sess, session)
}

// Suspend ends a connection of a session id that will be used again, as a client keying sessions
// by world name does: like Detach, but the listeners (a running script's) and the wanted
// subscriptions are kept for the next Attach.
func (c *Client) Suspend(session string) {
	s := c.sess[session]
	if s == nil || s.release == nil {
		return
	}
	c.Reset(session)
	s.unclaim(PlacePkg)
	s.release()
	s.release = nil
	_ = c.g.RemoveSupportsAs(session, owner, s.features...)
}

// Reset ends the current session on a connection that went away: pending commands fail with
// ErrSessionReset, the subscriptions, documents and claims of the session are dropped, and the
// welcome is forgotten. The wanted subscriptions and the listeners are kept, so the next
// GNext.Core.Welcome on this session sends the wanted subscriptions again. The engine calls it when
// GMCP goes off for the session.
func (c *Client) Reset(session string) {
	s := c.sess[session]
	if s == nil {
		return
	}
	ids := sortedIDs(s.cmds)
	failed := make([]*pendingCmd, 0, len(ids))
	for _, id := range ids {
		failed = append(failed, s.cmds[id])
	}
	for pkg := range s.claims {
		s.unclaim(pkg)
	}
	if s.release != nil {
		_ = c.claim(session, s, PlacePkg)
	}
	s.cmds = map[uint32]*pendingCmd{}
	s.welcome = nil
	s.since, s.asked = time.Time{}, 0
	s.active = map[string]SubEntry{}
	s.pending = map[string]bool{}
	s.docs = map[string]*doc{}
	s.epoch, s.haveEpoch = 0, false
	for _, p := range failed {
		p.done(Reply{}, ErrSessionReset)
	}
}

// Rename moves a session to a new id, for clients that key sessions by world name when the
// world is renamed while connected: its GNext state, listeners and claims, and the GMCP layer's
// state (gmcp.State.Rename). A listener that remembers the old id must be told by its owner.
func (c *Client) Rename(old, name string) {
	s := c.sess[old]
	if s == nil || old == name {
		return
	}
	c.Detach(name) // state the new id had is replaced
	c.g.Rename(old, name)
	delete(c.sess, old)
	s.name = name
	c.sess[name] = s
}

// Tick runs the loop's timed work: a greeting with no welcome is repeated, resyncs owed to the one-per-second rule are sent once the
// window has passed, and commands past their timeout fail with ErrTimeout.
func (c *Client) Tick() {
	now := c.o.Clock.Now()
	for _, name := range sortedKeys(c.sess) {
		s := c.sess[name]
		c.greetAgain(name, s, now)
		for _, pkg := range sortedKeys(s.docs) {
			if d := s.docs[pkg]; d.pending && now.Sub(d.lastReq) >= ResyncInterval {
				c.sendResync(name, s, pkg, d)
			}
		}
		var expired []*pendingCmd
		for _, id := range sortedIDs(s.cmds) {
			if p := s.cmds[id]; !now.Before(p.deadline) {
				expired = append(expired, p)
				delete(s.cmds, id)
			}
		}
		for _, p := range expired {
			p.done(Reply{}, ErrTimeout)
		}
	}
}

// Welcome returns the welcome of a session, when one has arrived.
func (c *Client) Welcome(session string) (Welcome, bool) {
	s := c.sess[session]
	if s == nil || s.welcome == nil {
		return Welcome{}, false
	}
	return *s.welcome, true
}

// get returns the state of a session, creating it.
func (c *Client) get(name string) *session {
	s := c.sess[name]
	if s == nil {
		s = &session{
			name:     name,
			active:   map[string]SubEntry{},
			pending:  map[string]bool{},
			wanted:   map[string]SubReq{},
			ordinary: map[string]string{},
			claims:   map[string]func(){},
			docs:     map[string]*doc{},
			data:     map[string][]hook[any]{},
			cmds:     map[uint32]*pendingCmd{},
		}
		c.sess[name] = s
	}
	return s
}

// live returns the state of an attached session.
func (c *Client) live(name string) (*session, error) {
	s := c.sess[name]
	if s == nil || s.release == nil {
		return nil, ErrNotAttached
	}
	return s, nil
}

// dispatch routes one message of an attached session.
func (c *Client) dispatch(session string, m gmcp.Message) {
	s := c.sess[session]
	if s == nil {
		return
	}
	if len(m.Package) > len(claimRoot) && strings.EqualFold(m.Package[:len(claimRoot)+1], claimRoot+".") {
		c.gnextMessage(session, s, m)
		return
	}
	c.dataMessage(session, s, m.Package, m.Data)
}

func (c *Client) gnextMessage(session string, s *session, m gmcp.Message) {
	switch strings.ToLower(m.Package) {
	case "gnext.core.welcome":
		c.onWelcome(session, s, m.Data)
	case "gnext.subscribed":
		c.onSubscribed(session, s, m.Data)
	case "gnext.cmd.reply":
		c.onReply(session, s, m.Data)
	default:
		// Unknown GNext messages are ignored, as GMCP requires of unknown packages (SPEC.2 section 2.5.3).
		for _, h := range slices.Clone(s.msgFns[strings.ToLower(m.Package)]) {
			h.fn(m.Data)
		}
	}
}

// fail reports a dropped message or a local fault to OnError.
func (c *Client) fail(session string, err error) {
	if c.o.OnError != nil {
		c.o.OnError(session, err)
	}
}

// sendJSON encodes v and sends it as pkg, after checking it against the server's max_body.
func (c *Client) sendJSON(session string, s *session, pkg string, v any) error {
	b, err := marshal(v)
	if err != nil {
		return err
	}
	if s.welcome != nil && s.welcome.Limits.MaxBody != nil && len(b) > *s.welcome.Limits.MaxBody {
		return ErrTooLarge
	}
	return c.g.Send(session, pkg, b)
}

// claim routes one data package of a session to dispatch.
func (c *Client) claim(session string, s *session, pkg string) error {
	if _, ok := s.claims[pkg]; ok {
		return nil
	}
	rel, err := c.g.ClaimExact(session, pkg, func(m gmcp.Message) { c.dispatch(s.name, m) })
	if err != nil {
		return err
	}
	s.claims[pkg] = rel
	return nil
}

// unclaim releases the claim of one data package, and drops its document.
func (s *session) unclaim(pkg string) {
	if rel, ok := s.claims[pkg]; ok {
		rel()
		delete(s.claims, pkg)
	}
	delete(s.docs, pkg)
}

// addHook appends a listener and returns its id.
func (c *Client) addHook() uint64 {
	c.nextHook++
	return c.nextHook
}

func removeHook[T any](list []hook[T], id uint64) []hook[T] {
	return slices.DeleteFunc(list, func(h hook[T]) bool { return h.id == id })
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func sortedIDs(m map[uint32]*pendingCmd) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

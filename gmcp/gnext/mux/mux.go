// SPDX-License-Identifier: GPL-3.0-or-later

// Package mux shares one GNext session with a game between several rendering clients, for a relay
// (docs/design/05-forwarding.md, "GMCP+ through a relay").
//
// A relay holds the game connection and draws nothing for its displays. Each display is a Port: it
// runs its own GNext client and GMCP+ presentation, installs the game's packages itself with its
// own consent, and talks to the game through the Mux. The Mux only moves and remembers protocol
// data: it never installs, runs or asks about a package, and it imports neither the presentation
// (gplus) nor the packaging standard.
//
//   - Capabilities: the game is told the union of the ports' presentation classes, widgets and
//     features, so it offers what any of them can draw; each port picks its own variants.
//   - Subscriptions: the union. A package is unsubscribed when no port wants it.
//   - Listened names (GMCP+ 2.3.3): the union is held in Core.Supports. The messages themselves are
//     ordinary GMCP, which a display gets as it gets any.
//   - Commands: ids are made unique towards the game; a reply goes only to the port that asked.
//   - Package state: "running" if any port runs it.
//   - Late and returning ports: the Mux keeps the welcome, the offers and inline chunks, and the
//     current document of each subscribed data package (merge patches applied), and hands them to a
//     joining port. Nothing else is kept: events and sounds go to whoever is there.
//
// The relay's own GNext client (its terminal, or packages its owner installed there) is the local
// port: its messages go through Send with LocalPort, and FromGame says what it is to be fed.
//
// A Mux holds no locks: every method runs on the engine loop.
package mux

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gmcp/gnext/internal/mergepatch"
)

// LocalPort is the id of the relay's own GNext client.
const LocalPort = ""

// Owner is the name the Mux holds Core.Supports entries under.
const Owner = "gnext-relay"

// Bounds. A game or a display that goes past them is cut off, never buffered without end.
const (
	MaxPorts       = 16
	MaxSubs        = 256      // data packages wanted by one port
	MaxDoc         = 1 << 20  // bytes of one cached document
	MaxDocs        = 8 << 20  // bytes of the cached documents of one session
	MaxOffers      = 64       // offers kept
	MaxChunked     = 2 << 20  // base64 bytes of inline chunks kept for one session
	MaxMessage     = 64 << 10 // one message from a port
	MaxPending     = 64       // commands of one port waiting for a reply
	CmdPerSecond   = 20       // commands of one port
	SendsPerSecond = 100      // messages of one port
	cmdExpiry      = 30 * time.Second
	defaultBody    = 16384
)

// Caps is what a port can draw and speaks (GNext.Core.Client and Core.Supports).
type Caps struct {
	Classes  []string `json:"classes,omitempty"`
	Widgets  []string `json:"widgets,omitempty"`
	Features []string `json:"features,omitempty"` // "GNext 1" and "GNext.Integrity 1" (SPEC.2 section 2.2.1)
	// Unsupported names the parts of the standard the port lacks (gnext.Parts), as it would in
	// GNext.Core.Client. The game is told only those that every joined port lacks.
	Unsupported []string `json:"unsupported,omitempty"`
	MaxBody     int      `json:"maxBody,omitempty"`
}

var classOrder = []string{"graphical", "cell", "text"}

// Features a port may ask the game for: GNext means the whole standard, and integrity is the one
// optional feature listed (ADR 0011). The parts a port lacks are Caps.Unsupported.
var knownFeatures = []string{"GNext 1", "GNext.Integrity 1"}

// Clean drops what is not a known class, feature or sane widget name.
func (c Caps) Clean() Caps {
	out := Caps{MaxBody: c.MaxBody}
	if out.MaxBody < 0 || out.MaxBody > 1<<20 {
		out.MaxBody = 0
	}
	for _, k := range classOrder {
		if slices.Contains(c.Classes, k) {
			out.Classes = append(out.Classes, k)
		}
	}
	for _, k := range knownFeatures {
		if slices.Contains(c.Features, k) {
			out.Features = append(out.Features, k)
		}
	}
	for _, k := range gnext.Parts {
		if slices.Contains(c.Unsupported, k) {
			out.Unsupported = append(out.Unsupported, k)
		}
	}
	for _, w := range c.Widgets {
		if len(out.Widgets) >= 32 {
			break
		}
		if w != "" && len(w) <= 32 && !slices.Contains(out.Widgets, w) &&
			strings.Trim(w, "abcdefghijklmnopqrstuvwxyz0123456789_-") == "" {
			out.Widgets = append(out.Widgets, w)
		}
	}
	slices.Sort(out.Widgets)
	return out
}

// Port is a remote rendering client's end of one session.
type Port interface {
	// Open starts the session's GNext stream afresh: the port drops what it held and attaches.
	Open()
	// Message delivers one GNext or data message.
	Message(pkg string, data json.RawMessage)
	// Close ends the stream: there is no GNext session now (the port stays joined).
	Close(reason string)
}

// Options configure a Mux.
type Options struct {
	// Send writes one GMCP message to a session's game (required).
	Send func(session, pkg string, data json.RawMessage) error
	// Supports holds Core.Supports entries of a session for the Mux (the GMCP layer tells the game
	// what is new) and reports whether the advertised list changed (required).
	Supports func(session string, entries []string) (changed bool)
	// Unsupports lets entries Supports held go, when no display listens any more.
	Unsupports func(session string, entries []string)
	// Greet greets a session's game again as a new client, with GNext withdrawn and asked for anew
	// (gmcp.State.Announce(session, "GNext")), so that a welcome it already sent is sent again
	// without the player being told that screens closed. nil: GNext alone is withdrawn and added.
	Greet func(session string) error
	// Local delivers a message made by the Mux (not by the game) to the relay's own client.
	Local func(session, pkg string, data json.RawMessage)
	Now   func() time.Time
}

// Mux is the GNext side of every session a relay holds.
type Mux struct {
	o        Options
	sessions map[string]*session
}

type session struct {
	up bool // GMCP is on
	// carried: the connection outlived the relay's restart, so entries added here may be old news
	// to the game and bring no welcome by themselves
	carried bool
	since   time.Time // when Tick first saw no welcome for the displays
	again   int       // greetings repeated since
	host    string
	port    int

	ports map[string]*port
	local *port // the relay's own client, once it has said anything

	held    []string // features held through Options.Supports
	heard   []string // listened entries held through Options.Supports
	client  string   // the last GNext.Core.Client sent
	welcome json.RawMessage
	w       welcome
	offers  map[string]Offer
	order   []string                     // offer ids, as first seen
	chunks  map[string][]json.RawMessage // id@version -> chunk messages
	chunked int
	subs    []json.RawMessage // the entries of the last GNext.Subscribed
	docs    map[string]*doc
	docSize int
	cmds    map[uint32]pending
	nextCmd uint32
	states  map[string]map[string]string // id@version -> port -> state
	sent    map[string]string            // id@version -> the state the game was told
	resync  map[string]time.Time
}

type port struct {
	id    string
	p     Port // nil: the local port
	caps  Caps
	open  bool            // Open was called and no Close since
	wants map[string]bool // data packages
	names []string        // listened names, as Core.Supports entries
	told  map[string]bool // packages it was told are active
	cmds  bucket
	sends bucket
}

type bucket struct {
	at time.Time
	n  int
}

func (b *bucket) take(now time.Time, max int) bool {
	if now.Sub(b.at) >= time.Second {
		b.at, b.n = now, 0
	}
	b.n++
	return b.n <= max
}

type pending struct {
	port string
	id   uint32
	at   time.Time
}

type doc struct {
	val  any
	size int
	q    uint64 // the integrity counter, 0 without
	have bool
}

type welcome struct {
	Features map[string]int `json:"features"`
	Packages []Offer        `json:"packages"`
	Assets   *struct {
		Origin string `json:"origin"`
		Base   string `json:"base"`
	} `json:"assets"`
	Limits struct {
		MaxSubs *int `json:"max_subs"`
	} `json:"limits"`
}

// Offer is a package the game offered (GNext.Package.Offer), as far as a relay needs it.
type Offer struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Manifest string `json:"manifest_sha256,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	Size     int64  `json:"size,omitempty"`
	URL      string `json:"url,omitempty"`
}

// New returns an empty Mux.
func New(o Options) *Mux {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Mux{o: o, sessions: map[string]*session{}}
}

func (m *Mux) get(name string) *session {
	s := m.sessions[name]
	if s == nil {
		s = &session{ports: map[string]*port{}}
		s.reset()
		m.sessions[name] = s
	}
	return s
}

// reset forgets what belongs to the game's GNext session.
func (s *session) reset() {
	s.client, s.welcome, s.w = "", nil, welcome{}
	s.since, s.again = time.Time{}, 0
	s.offers, s.order = map[string]Offer{}, nil
	s.chunks, s.chunked = map[string][]json.RawMessage{}, 0
	s.subs, s.docs, s.docSize = nil, map[string]*doc{}, 0
	s.cmds = map[uint32]pending{}
	s.states, s.sent = map[string]map[string]string{}, map[string]string{}
	s.resync = map[string]time.Time{}
	for _, p := range s.ports {
		p.wants, p.told, p.names = map[string]bool{}, map[string]bool{}, nil
	}
	if s.local != nil {
		s.local.wants, s.local.told = map[string]bool{}, map[string]bool{}
		s.local.caps = Caps{}
	}
}

func newPort(id string, p Port, c Caps) *port {
	return &port{id: id, p: p, caps: c, wants: map[string]bool{}, told: map[string]bool{}}
}

// Up says GMCP came on for a session at host:port. Call it before GMCP's Core.Supports.Set goes
// out, so that it already names what the joined ports want.
func (m *Mux) Up(name, host string, portNo int) {
	s := m.get(name)
	m.unlisten(name, s)
	s.reset()
	s.up, s.carried, s.host, s.port, s.held = true, false, host, portNo, nil
	for _, p := range s.sorted() {
		p.open = true
		p.p.Open()
	}
	m.hold(name, s)
}

// Resume is Up for a connection carried across a restart of the relay: the game still has the
// entries this process advertises, so it is asked for its welcome again.
func (m *Mux) Resume(name, host string, portNo int) {
	m.Up(name, host, portNo)
	m.get(name).carried = true
	if m.Remote(name) {
		m.askWelcome(name)
	}
}

// Down says the game's GNext session ended. Ports stay joined.
func (m *Mux) Down(name, reason string) {
	s := m.sessions[name]
	if s == nil || !s.up {
		return
	}
	s.up, s.held = false, nil
	m.unlisten(name, s)
	s.reset()
	for _, p := range s.sorted() {
		if p.open {
			p.open = false
			p.p.Close(reason)
		}
	}
}

// Drop forgets a session whose world is gone.
func (m *Mux) Drop(name string) {
	m.Down(name, "ended")
	delete(m.sessions, name)
}

// Rename follows a world renamed while connected.
func (m *Mux) Rename(old, name string) {
	if s := m.sessions[old]; s != nil && old != name {
		delete(m.sessions, old)
		m.sessions[name] = s
	}
}

// Game is the address of a session's game as the relay connected to it.
func (m *Mux) Game(name string) (host string, portNo int, ok bool) {
	if s := m.sessions[name]; s != nil && s.up {
		return s.host, s.port, true
	}
	return "", 0, false
}

// Remote reports whether any rendering client is joined to a session.
func (m *Mux) Remote(name string) bool {
	s := m.sessions[name]
	return s != nil && len(s.ports) > 0
}

func (s *session) sorted() []*port {
	ids := make([]string, 0, len(s.ports))
	for id := range s.ports {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]*port, len(ids))
	for i, id := range ids {
		out[i] = s.ports[id]
	}
	return out
}

// union is what the game is told about the ports.
func (s *session) union() Caps {
	var u Caps
	all := s.sorted()
	if s.local != nil && len(s.local.caps.Classes) > 0 {
		all = append(all, s.local)
	}
	minBody := 0
	for i, p := range all {
		if i == 0 {
			u.Unsupported = slices.Clone(p.caps.Unsupported)
		} else { // a part is lacking only when every display lacks it
			u.Unsupported = slices.DeleteFunc(u.Unsupported, func(k string) bool { return !slices.Contains(p.caps.Unsupported, k) })
		}
		for _, c := range p.caps.Classes {
			if !slices.Contains(u.Classes, c) {
				u.Classes = append(u.Classes, c)
			}
		}
		for _, w := range p.caps.Widgets {
			if !slices.Contains(u.Widgets, w) {
				u.Widgets = append(u.Widgets, w)
			}
		}
		b := p.caps.MaxBody
		if b == 0 {
			b = defaultBody
		}
		if minBody == 0 || b < minBody {
			minBody = b
		}
	}
	if len(u.Classes) == 0 {
		u.Classes = []string{"text"}
	}
	slices.SortFunc(u.Classes, func(a, b string) int { return slices.Index(classOrder, a) - slices.Index(classOrder, b) })
	slices.Sort(u.Widgets)
	u.MaxBody = minBody
	return u
}

// hold keeps the features the remote ports want advertised, and reports whether the game is told
// anything new (which makes it send a welcome).
func (m *Mux) hold(name string, s *session) (added bool) {
	if !s.up {
		return false
	}
	var more []string
	for _, p := range s.sorted() {
		for _, f := range p.caps.Features {
			if !slices.Contains(s.held, f) && !slices.Contains(more, f) {
				more = append(more, f)
			}
		}
	}
	if len(more) == 0 {
		return false
	}
	// in the order a client announces them
	slices.SortFunc(more, func(a, b string) int { return slices.Index(knownFeatures, a) - slices.Index(knownFeatures, b) })
	s.held = append(s.held, more...)
	return m.o.Supports(name, more)
}

// maxListen bounds the names one display listens for.
const maxListen = 64

// listen takes what a display's packages listen for now.
func (m *Mux) listen(name string, s *session, p *port, b json.RawMessage) {
	var body struct {
		Names []string `json:"names"`
	}
	if json.Unmarshal(b, &body) != nil {
		return
	}
	p.names = nil
	for _, n := range body.Names {
		if len(p.names) < maxListen && len(n) <= 128 && gmcp.ValidListen(n) {
			p.names = append(p.names, gmcp.ListenEntry(n))
		}
	}
	m.relisten(name, s)
}

// relisten brings Core.Supports into step with what the displays listen for.
func (m *Mux) relisten(name string, s *session) {
	if !s.up {
		return
	}
	var want []string
	for _, p := range s.sorted() {
		for _, e := range p.names {
			if !slices.Contains(want, e) {
				want = append(want, e)
			}
		}
	}
	has := func(list []string) func(string) bool {
		return func(e string) bool { return slices.Contains(list, e) }
	}
	add := slices.DeleteFunc(slices.Clone(want), has(s.heard))
	gone := slices.DeleteFunc(slices.Clone(s.heard), has(want))
	s.heard = want
	if len(add) > 0 {
		m.o.Supports(name, add)
	}
	if len(gone) > 0 && m.o.Unsupports != nil {
		m.o.Unsupports(name, gone)
	}
}

// unlisten lets all of them go.
func (m *Mux) unlisten(name string, s *session) {
	if len(s.heard) > 0 && m.o.Unsupports != nil {
		m.o.Unsupports(name, s.heard)
	}
	s.heard = nil
}

// sendClient tells the game the ports' capabilities when they changed since it was last told.
func (m *Mux) sendClient(name string, s *session) (changed bool) {
	if !s.up || s.welcome == nil {
		return false
	}
	u := s.union()
	body := map[string]any{"classes": u.Classes}
	if len(u.Widgets) > 0 {
		body["widgets"] = u.Widgets
	}
	if len(u.Unsupported) > 0 {
		body["unsupported"] = u.Unsupported
	}
	if u.MaxBody != 0 && u.MaxBody != defaultBody {
		body["max_body"] = u.MaxBody
	}
	b, _ := json.Marshal(body)
	if string(b) == s.client {
		return false
	}
	s.client = string(b)
	_ = m.o.Send(name, "GNext.Core.Client", b)
	return true
}

// askWelcome makes the game send GNext.Core.Welcome again, which a game does after a change to the
// GNext entry (GMCP+ 2.2.3). The entry is sent again, withdrawing nothing: removing it would end the
// subscriptions and places of the session.
func (m *Mux) askWelcome(name string) {
	_ = m.o.Send(name, "Core.Supports.Add", json.RawMessage(`["GNext 1"]`))
}

// askAgain is when a game that sent the displays no welcome is asked again, as gnext.Client does.
var askAgain = []time.Duration{2 * time.Second, 6 * time.Second, 20 * time.Second, time.Minute}

// Tick asks a game again for the welcome the joined displays still wait for: it may have lost the
// relay's greeting (accepted before the server could read). Call it from the loop.
func (m *Mux) Tick() {
	now := m.o.Now()
	for name, s := range m.sessions {
		if !s.up || s.welcome != nil || len(s.ports) == 0 || len(s.held) == 0 {
			continue
		}
		if s.since.IsZero() {
			s.since = now
			continue
		}
		if s.again >= len(askAgain) || now.Sub(s.since) < askAgain[s.again] {
			continue
		}
		s.again++
		if m.o.Greet != nil {
			_ = m.o.Greet(name)
			continue
		}
		b, _ := json.Marshal(s.held)
		_ = m.o.Send(name, "Core.Supports.Remove", json.RawMessage(`["GNext"]`))
		_ = m.o.Send(name, "Core.Supports.Add", b)
	}
}

// Join adds a rendering client to a session, or updates its capabilities. A new one is given the
// session as it is now.
func (m *Mux) Join(name, id string, p Port, c Caps) error {
	if id == LocalPort || p == nil {
		return errors.New("gnext mux: a port needs an id")
	}
	s := m.get(name)
	old := s.ports[id]
	if old == nil && len(s.ports) >= MaxPorts {
		return errors.New("gnext mux: too many displays on this session")
	}
	c = c.Clean()
	before := s.union()
	n := newPort(id, p, c)
	if old != nil {
		m.orphans(name, s, old)
		n.names = old.names // until it says again
	}
	s.ports[id] = n
	if !s.up {
		return nil
	}
	n.open = true
	p.Open()
	added := m.hold(name, s)
	if s.welcome == nil {
		// either the entries just added bring a welcome, or one is asked for
		if !added || s.carried {
			m.askWelcome(name)
		}
		return nil
	}
	m.snapshot(s, n)
	m.sendClient(name, s)
	after := s.union()
	wider := !subset(after.Classes, before.Classes) || !subset(after.Widgets, before.Widgets)
	if wider && !added {
		m.askWelcome(name) // so the game offers what this display can draw
	}
	return nil
}

func subset(a, of []string) bool {
	return !slices.ContainsFunc(a, func(x string) bool { return !slices.Contains(of, x) })
}

// snapshot gives a joining port the welcome and what followed it.
func (m *Mux) snapshot(s *session, p *port) {
	p.p.Message("GNext.Core.Welcome", s.welcome)
	for _, id := range s.order {
		o := s.offers[id]
		if !slices.ContainsFunc(s.w.Packages, func(x Offer) bool { return x == o }) {
			b, _ := json.Marshal(o)
			p.p.Message("GNext.Package.Offer", b)
		}
		for _, c := range s.chunks[o.ID+"@"+o.Version] {
			p.p.Message("GNext.Package.Chunk", c)
		}
	}
}

// Leave removes a port from a session.
func (m *Mux) Leave(name, id string) {
	s := m.sessions[name]
	if s == nil {
		return
	}
	p := s.ports[id]
	if p == nil {
		return
	}
	delete(s.ports, id)
	m.relisten(name, s)
	m.orphans(name, s, p)
	for g, c := range s.cmds {
		if c.port == id {
			delete(s.cmds, g)
		}
	}
	for _, st := range s.states {
		delete(st, id)
	}
	m.sendClient(name, s)
}

// LeaveAll removes a port from every session (its connection went).
func (m *Mux) LeaveAll(id string) {
	for name := range m.sessions {
		m.Leave(name, id)
	}
}

// Rejoin gives a port every session it is in again (its connection dropped what was queued).
func (m *Mux) Rejoin(id string) {
	for name, s := range m.sessions {
		if p := s.ports[id]; p != nil && s.up {
			_ = m.Join(name, id, p.p, p.caps)
		}
	}
}

// Joined lists a port's sessions and its capabilities (to carry it across a restart).
func (m *Mux) Joined(id string) map[string]Caps {
	out := map[string]Caps{}
	for name, s := range m.sessions {
		if p := s.ports[id]; p != nil {
			out[name] = p.caps
		}
	}
	return out
}

func (s *session) wanted(pkg, except string) bool {
	for id, p := range s.ports {
		if id != except && p.wants[pkg] {
			return true
		}
	}
	return s.local != nil && except != LocalPort && s.local.wants[pkg]
}

// orphans unsubscribes what only a departing port wanted.
func (m *Mux) orphans(name string, s *session, p *port) {
	var gone []string
	for pkg := range p.wants {
		if !s.wanted(pkg, p.id) {
			gone = append(gone, pkg)
		}
	}
	if len(gone) == 0 || !s.up || s.welcome == nil {
		return
	}
	slices.Sort(gone)
	b, _ := json.Marshal(map[string]any{"pkgs": gone})
	_ = m.o.Send(name, "GNext.Unsubscribe", b)
	for _, pkg := range gone {
		s.forget(pkg)
	}
}

func (s *session) forget(pkg string) {
	if d := s.docs[pkg]; d != nil {
		s.docSize -= d.size
		delete(s.docs, pkg)
	}
	s.subs = slices.DeleteFunc(s.subs, func(e json.RawMessage) bool { return entryOf(e).Pkg == pkg })
}

type subEntry struct {
	Pkg    string `json:"pkg"`
	Source string `json:"source"`
	OK     *bool  `json:"ok"`
}

func (e subEntry) rejected() bool { return e.OK != nil && !*e.OK }

func entryOf(raw json.RawMessage) subEntry {
	var e subEntry
	_ = json.Unmarshal(raw, &e)
	return e
}

func (m *Mux) deliver(name string, p *port, pkg string, b json.RawMessage) {
	if p.p != nil {
		if p.open {
			p.p.Message(pkg, b)
		}
		return
	}
	if m.o.Local != nil {
		m.o.Local(name, pkg, b)
	}
}

// subscribedFor is the GNext.Subscribed one port is shown, and the packages newly listed to it
// whose documents it is then owed.
func (s *session) subscribedFor(p *port, entries []json.RawMessage) (json.RawMessage, []string) {
	list := []json.RawMessage{}
	told := map[string]bool{}
	var owed []string
	for _, raw := range entries {
		e := entryOf(raw)
		if !p.wants[e.Pkg] && e.Source != "server" {
			continue
		}
		list = append(list, raw)
		if e.rejected() {
			continue
		}
		told[e.Pkg] = true
		if !p.told[e.Pkg] && s.docs[e.Pkg] != nil {
			owed = append(owed, e.Pkg)
		}
	}
	p.told = told
	b, _ := json.Marshal(map[string]any{"subs": list})
	return b, owed
}

func (m *Mux) tell(name string, s *session, p *port) {
	b, owed := s.subscribedFor(p, s.subs)
	m.deliver(name, p, "GNext.Subscribed", b)
	for _, pkg := range owed {
		m.sendDoc(name, s, p, pkg)
	}
}

func (m *Mux) sendDoc(name string, s *session, p *port, pkg string) {
	d := s.docs[pkg]
	if d == nil || !d.have {
		return
	}
	// the document is the message body; only with integrity is it wrapped (SPEC.2 2.3.2, ADR 0009)
	var body any = d.val
	if d.q != 0 {
		body = map[string]any{"q": d.q, "f": d.val}
	}
	b, err := json.Marshal(body)
	if err == nil {
		m.deliver(name, p, pkg, b)
	}
}

// IsRelayName reports whether a message name is one reserved for a relay and its displays
// (SPEC.2 2.1.4): it is never sent to a game and never taken from one.
func IsRelayName(pkg string) bool { return gnext.IsRelayName(pkg) }

// ErrRefused is a message of a port the relay does not pass on.
var ErrRefused = errors.New("gnext mux: a display may not send that through the relay")

// Send takes one message a port's GNext client sends to the game.
func (m *Mux) Send(name, id, pkg string, b json.RawMessage) error {
	s := m.sessions[name]
	var p *port
	if id == LocalPort {
		s = m.get(name)
		if s.local == nil {
			s.local = newPort(LocalPort, nil, Caps{})
		}
		p = s.local
	} else if s != nil {
		p = s.ports[id]
	}
	if p == nil {
		return errors.New("gnext mux: this display has not joined the session")
	}
	if !s.up {
		return errors.New("gnext mux: the game has no GMCP now")
	}
	now := m.o.Now()
	if id != LocalPort {
		if len(b) > MaxMessage || !json.Valid(b) {
			return ErrRefused
		}
		if !p.sends.take(now, SendsPerSecond) {
			return errors.New("gnext mux: too many messages")
		}
	}
	if IsRelayName(pkg) {
		// names under GNext.Relay. pass between a relay and its displays and never reach a game (ADR 0007)
		if pkg == gnext.RelayListen && id != LocalPort { // the relay's own client holds its entries itself
			m.listen(name, s, p, b)
			return nil
		}
		if id == LocalPort {
			return nil
		}
		return ErrRefused
	}
	switch pkg {
	case "GNext.Subscribe":
		return m.subscribe(name, s, p, b)
	case "GNext.Unsubscribe":
		return m.unsubscribe(name, s, p, b)
	case "GNext.Cmd":
		return m.command(name, s, p, b, now)
	case "GNext.Resync":
		var r struct {
			Pkg string `json:"pkg"`
		}
		if json.Unmarshal(b, &r) != nil || !p.wants[r.Pkg] && id != LocalPort {
			return nil
		}
		if now.Sub(s.resync[r.Pkg]) < time.Second {
			return nil
		}
		s.resync[r.Pkg] = now
		return m.o.Send(name, pkg, b)
	case "GNext.Package.State":
		return m.state(name, s, p, b)
	case "GNext.Support.Report":
		return m.o.Send(name, pkg, b)
	case "GNext.Core.Client":
		if id != LocalPort {
			return nil // the join said it
		}
		var c Caps
		var body struct {
			Classes []string `json:"classes"`
			Widgets []string `json:"widgets"`
			MaxBody int      `json:"max_body"`
			// the parts the relay's own client lacks (SPEC.2 2.2.1)
			Unsupported []string `json:"unsupported"`
		}
		if json.Unmarshal(b, &body) != nil {
			return m.o.Send(name, pkg, b)
		}
		c = Caps{Classes: body.Classes, Widgets: body.Widgets, MaxBody: body.MaxBody, Unsupported: body.Unsupported}.Clean()
		p.caps = c
		if len(s.ports) == 0 {
			s.client = ""
			return m.o.Send(name, pkg, b)
		}
		m.sendClient(name, s)
		return nil
	}
	if id == LocalPort {
		return m.o.Send(name, pkg, b)
	}
	return ErrRefused
}

type subReq struct {
	Pkg    string          `json:"pkg"`
	RateMS int             `json:"rate_ms,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
}

func (m *Mux) subscribe(name string, s *session, p *port, b json.RawMessage) error {
	var body struct {
		Subs []subReq `json:"subs"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return err
	}
	union := map[string]bool{}
	for _, q := range s.sorted() {
		for k := range q.wants {
			union[k] = true
		}
	}
	if s.local != nil {
		for k := range s.local.wants {
			union[k] = true
		}
	}
	var forward []subReq
	var refused []json.RawMessage
	cached := false
	for _, r := range body.Subs {
		over := !p.wants[r.Pkg] && len(p.wants) >= MaxSubs
		if max := s.w.Limits.MaxSubs; max != nil && !union[r.Pkg] && len(union) >= *max {
			over = true
		}
		if gnext.Ordinary(r.Pkg) {
			// packages of other specifications are asked for with Core.Supports, never subscribed
			// (ADR 0009): a display names them to the relay in GNext.Relay.Listen
			e, _ := json.Marshal(map[string]any{"pkg": r.Pkg, "ok": false, "err": "not_subscribable", "source": "client"})
			refused = append(refused, e)
			continue
		}
		if r.Pkg == "" || len(r.Pkg) > 64 || over {
			e, _ := json.Marshal(map[string]any{"pkg": r.Pkg, "ok": false, "err": "too_many_subs", "source": "client"})
			refused = append(refused, e)
			continue
		}
		union[r.Pkg] = true
		p.wants[r.Pkg] = true
		forward = append(forward, r)
		cached = cached || slices.ContainsFunc(s.subs, func(e json.RawMessage) bool { return entryOf(e).Pkg == r.Pkg })
	}
	// what is known already goes at once; the game is still asked, and answers with a snapshot
	if cached || len(refused) > 0 {
		for _, e := range refused {
			p.wants[entryOf(e).Pkg] = true // so that the refusal is shown to this display
		}
		out, owed := s.subscribedFor(p, append(slices.Clone(s.subs), refused...))
		m.deliver(name, p, "GNext.Subscribed", out)
		for _, pkg := range owed {
			m.sendDoc(name, s, p, pkg)
		}
		for _, e := range refused {
			delete(p.wants, entryOf(e).Pkg)
		}
	}
	if len(forward) == 0 {
		return nil
	}
	out, _ := json.Marshal(map[string]any{"subs": forward})
	return m.o.Send(name, "GNext.Subscribe", out)
}

func (m *Mux) unsubscribe(name string, s *session, p *port, b json.RawMessage) error {
	var body struct {
		Pkgs []string `json:"pkgs"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return err
	}
	var gone []string
	for _, pkg := range body.Pkgs {
		if !p.wants[pkg] {
			continue
		}
		delete(p.wants, pkg)
		delete(p.told, pkg)
		if !s.wanted(pkg, p.id) {
			gone = append(gone, pkg)
		}
	}
	if len(gone) == 0 {
		m.tell(name, s, p) // others still want it: this port is answered here
		return nil
	}
	for _, pkg := range gone {
		s.forget(pkg)
	}
	out, _ := json.Marshal(map[string]any{"pkgs": gone})
	return m.o.Send(name, "GNext.Unsubscribe", out)
}

func (m *Mux) command(name string, s *session, p *port, b json.RawMessage, now time.Time) error {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(b, &body); err != nil {
		return err
	}
	id, err := strconv.ParseUint(string(body["id"]), 10, 32)
	if err != nil {
		return ErrRefused
	}
	refuse := func(code string) {
		r, _ := json.Marshal(map[string]any{"id": id, "ok": false, "err": code, "hint": "the relay did not pass the command on: " + code})
		m.deliver(name, p, "GNext.Cmd.Reply", r)
	}
	waiting := 0
	for g, c := range s.cmds {
		switch {
		case now.Sub(c.at) > cmdExpiry:
			delete(s.cmds, g)
		case c.port == p.id:
			waiting++
		}
	}
	if p.id != LocalPort && (waiting >= MaxPending || !p.cmds.take(now, CmdPerSecond)) {
		refuse("rate_limited")
		return nil
	}
	s.nextCmd++
	if s.nextCmd == 0 {
		s.nextCmd = 1
	}
	s.cmds[s.nextCmd] = pending{port: p.id, id: uint32(id), at: now}
	body["id"] = json.RawMessage(strconv.FormatUint(uint64(s.nextCmd), 10))
	out, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return m.o.Send(name, "GNext.Cmd", out)
}

// state passes a package's outcome to the game: running if any display runs it.
func (m *Mux) state(name string, s *session, p *port, b json.RawMessage) error {
	var body struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		State   string `json:"state"`
		Reason  string `json:"reason"`
	}
	if json.Unmarshal(b, &body) != nil || len(body.ID) > 256 || len(body.Version) > 64 {
		return ErrRefused
	}
	switch body.State {
	case "running", "refused", "failed": // "stored" is only ever a server's (SPEC.3 3.3.14)
	default:
		return ErrRefused
	}
	key := body.ID + "@" + body.Version
	st := s.states[key]
	if st == nil {
		if len(s.states) >= 4*MaxOffers {
			return nil
		}
		st = map[string]string{}
		s.states[key] = st
	}
	st[p.id] = body.State
	if body.State != "running" {
		for _, v := range st {
			if v == "running" {
				return nil // another display runs it
			}
		}
	}
	if s.sent[key] == body.State {
		return nil
	}
	s.sent[key] = body.State
	return m.o.Send(name, "GNext.Package.State", b)
}

// FromGame takes one GMCP message the game sent on a session. It passes it to the joined ports as
// they are to see it, and says what the relay's own client is to be fed (local false: nothing) and
// whether the relay records it in its scrollback for displays that only read GMCP.
func (m *Mux) FromGame(name, pkg string, b []byte) (localData []byte, local, record bool) {
	if IsRelayName(pkg) {
		return nil, false, false // a game must not send it, and it is ignored (SPEC.2 2.1.4, ADR 0007)
	}
	s := m.sessions[name]
	if s == nil || !s.up {
		return b, true, true
	}
	remote := len(s.ports) > 0
	raw := json.RawMessage(b)
	if len(strings.TrimSpace(string(b))) == 0 {
		raw = json.RawMessage("{}")
	}
	if !strings.HasPrefix(pkg, "GNext.") {
		if !s.wanted(pkg, "\x00") && !slices.ContainsFunc(s.subs, func(e json.RawMessage) bool { return entryOf(e).Pkg == pkg }) {
			return b, true, true
		}
		if !json.Valid(raw) {
			return b, true, true
		}
		s.apply(pkg, raw)
		server := slices.ContainsFunc(s.subs, func(e json.RawMessage) bool {
			x := entryOf(e)
			return x.Pkg == pkg && x.Source == "server"
		})
		mine := false
		for _, p := range s.sorted() {
			if p.wants[pkg] || server {
				mine = true
				m.deliver(name, p, pkg, raw)
			}
		}
		return b, true, !mine
	}
	if !json.Valid(raw) {
		return b, true, !remote
	}
	switch pkg {
	case "GNext.Core.Welcome":
		var w welcome
		if json.Unmarshal(raw, &w) != nil {
			break
		}
		s.welcome, s.w, s.client, s.carried = slices.Clone(raw), w, "", false
		s.offers, s.order = map[string]Offer{}, nil
		for _, o := range w.Packages {
			s.offer(o)
		}
		if remote {
			m.sendClient(name, s)
		}
	case "GNext.Package.Offer":
		var o Offer
		if json.Unmarshal(raw, &o) == nil {
			s.offer(o)
		}
	case "GNext.Package.Chunk":
		var c struct {
			ID      string `json:"id"`
			Version string `json:"version"`
			N       int    `json:"n"`
		}
		key := ""
		if json.Unmarshal(raw, &c) == nil {
			key = c.ID + "@" + c.Version
		}
		if o, ok := s.offers[c.ID]; ok && o.Version == c.Version && c.N >= 1 {
			if c.N == 1 {
				for _, old := range s.chunks[key] {
					s.chunked -= len(old)
				}
				delete(s.chunks, key)
			}
			if s.chunked+len(raw) <= MaxChunked && len(s.chunks[key]) < 256 {
				s.chunks[key] = append(s.chunks[key], slices.Clone(raw))
				s.chunked += len(raw)
			}
		}
	case "GNext.Subscribed":
		var body struct {
			Subs []json.RawMessage `json:"subs"`
		}
		if json.Unmarshal(raw, &body) != nil || len(body.Subs) > 4*MaxSubs {
			break
		}
		s.subs = nil
		var rejected []string
		for _, e := range body.Subs {
			if x := entryOf(e); x.rejected() {
				rejected = append(rejected, x.Pkg)
			} else {
				s.subs = append(s.subs, e)
			}
		}
		for p, d := range s.docs {
			if !slices.ContainsFunc(s.subs, func(e json.RawMessage) bool { return entryOf(e).Pkg == p }) && !s.wanted(p, "\x00") {
				s.docSize -= d.size
				delete(s.docs, p)
			}
		}
		for _, p := range s.sorted() {
			out, owed := s.subscribedFor(p, body.Subs)
			m.deliver(name, p, pkg, out)
			for _, k := range owed {
				m.sendDoc(name, s, p, k)
			}
		}
		localOut, localOK := raw, true
		if s.local != nil && remote {
			localOut, _ = s.subscribedFor(s.local, body.Subs)
		}
		for _, x := range rejected {
			for _, p := range s.ports {
				delete(p.wants, x)
			}
			if s.local != nil {
				delete(s.local.wants, x)
			}
		}
		return localOut, localOK, !remote
	case "GNext.Cmd.Reply":
		var body map[string]json.RawMessage
		if json.Unmarshal(raw, &body) != nil {
			return b, true, !remote
		}
		id, err := strconv.ParseUint(string(body["id"]), 10, 32)
		c, ok := s.cmds[uint32(id)]
		if err != nil || !ok {
			if !remote {
				return b, true, true // the relay's own scripts may have sent it themselves
			}
			return nil, false, false // nobody's: never to a port that did not ask
		}
		delete(s.cmds, uint32(id))
		body["id"] = json.RawMessage(strconv.FormatUint(uint64(c.id), 10))
		out, _ := json.Marshal(body)
		if c.port == LocalPort {
			return out, true, !remote
		}
		if p := s.ports[c.port]; p != nil {
			m.deliver(name, p, pkg, out)
		}
		return nil, false, !remote
	}
	for _, p := range s.sorted() {
		m.deliver(name, p, pkg, raw)
	}
	return b, true, !remote
}

func (s *session) offer(o Offer) {
	if o.ID == "" || len(o.ID) > 256 || len(o.URL) > 4096 {
		return
	}
	if _, ok := s.offers[o.ID]; !ok {
		if len(s.order) >= MaxOffers {
			return
		}
		s.order = append(s.order, o.ID)
	}
	s.offers[o.ID] = o
}

// apply keeps the current document of a subscribed package (GMCP+ 2.3.2): the message body is the
// whole document, or a patch, or with integrity the wrapper that carries the counter.
func (s *session) apply(pkg string, raw json.RawMessage) {
	body, err := gnext.ReadData(raw, s.w.Features["GNext.Integrity"] > 0)
	if err != nil {
		return
	}
	d := s.docs[pkg]
	drop := func() {
		if d != nil {
			s.docSize -= d.size
			delete(s.docs, pkg)
		}
	}
	val, err := mergepatch.Decode(body.Payload)
	if err != nil {
		drop()
		return
	}
	if !body.Whole {
		switch {
		case d == nil || !d.have:
			return // a patch with nothing to patch: a joining port asks for a resync
		case body.Q != 0 && body.Q != d.q+1:
			if body.Q > d.q {
				drop() // a gap: the document cannot be trusted
			}
			return
		}
		val = mergepatch.MergePatch(d.val, val)
	}
	b, err := json.Marshal(val)
	if err != nil || len(b) > MaxDoc {
		drop()
		return
	}
	if d == nil {
		d = &doc{}
		s.docs[pkg] = d
	}
	s.docSize += len(b) - d.size
	d.val, d.size, d.q, d.have = val, len(b), body.Q, true
	if s.docSize > MaxDocs {
		drop()
	}
}

// Fetch is what a relay needs to fetch an offered archive for a display: the offer, as the game
// made it, and the address its bytes are at (the offer's, or the welcome's assets). A display names
// an offer, never an address.
func (m *Mux) Fetch(name, portID, id, version, manifest string) (Offer, error) {
	s := m.sessions[name]
	if s == nil || s.ports[portID] == nil || !s.up {
		return Offer{}, errors.New("this display has not joined the session")
	}
	o, ok := s.offers[id]
	if !ok || o.Version != version || o.Manifest != manifest {
		return Offer{}, errors.New("the game offers no such package")
	}
	if o.URL == "" && s.w.Assets != nil && o.SHA256 != "" && validSHA(o.SHA256) {
		o.URL = s.w.Assets.Origin + s.w.Assets.Base + "/blob/" + o.SHA256 + ".mudcpk"
	}
	if o.URL == "" {
		return Offer{}, errors.New("the offer has no address")
	}
	return o, nil
}

func validSHA(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil && len(s) == 64
}

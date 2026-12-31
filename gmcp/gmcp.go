// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// Emitter receives the events a message raises. Calls happen on the loop, after the tree is
// updated, so handlers read the new state.
type Emitter interface {
	Emit(session, name string, args ...any)
}

// Sender writes one GMCP payload ("Package.Name data", no telnet framing) to a session.
type Sender interface {
	SendGMCP(session string, payload []byte) error
}

// Event names besides the per-package "gmcp.<Package>" ones.
const (
	EventEnabled  = "gmcp.enabled"  // GMCP negotiated on a session (Mudlet: sysProtocolEnabled "GMCP")
	EventDisabled = "gmcp.disabled" // GMCP switched off (Mudlet: sysProtocolDisabled "GMCP")
)

// DefaultMergeKeys are the packages merged instead of replaced, as Mudlet does by default.
var DefaultMergeKeys = []string{"Char.Status"}

// DefaultSupports are the packages a client advertises in Core.Supports.Set out of the box (what wpmu
// announced before this layer existed, kept byte for byte). Register them with RegisterSupports.
var DefaultSupports = []string{"Char 1", "Room 1", "Comm 1", "Core 1", "Group 1", "Client.Media 1"}

// Errors.
var (
	ErrNotEnabled = errors.New("gmcp: not enabled on this session")
	ErrBadName    = errors.New("gmcp: bad package name")
	ErrClaimed    = errors.New("gmcp: namespace already claimed")
)

// Options configure a State.
type Options struct {
	Client, Version string   // Core.Hello
	Emitter         Emitter  // may be nil (no events)
	Sender          Sender   // may be nil (Send fails with ErrNotEnabled)
	MergeKeys       []string // nil means DefaultMergeKeys
}

// Message is one received GMCP message.
type Message struct {
	Session string
	Package string          // "Char.Vitals"
	Data    json.RawMessage // the decoded data, re-encoded ("{}" for an empty body)
	Bare    bool            // the message was its name alone
}

// State is loop-owned: GMCP state for every session. It holds no locks and does no I/O itself.
type State struct {
	o           Options
	sessions    map[string]*sess
	global      supports // entries every session advertises (lang bindings, built-ins)
	claims      map[string]func(Message)
	observers   []func(Message)
	scriptErrAt map[string]time.Time // when each callback's script_error was last reported (support.go)
}

type sess struct {
	tree      map[string]any
	enabled   bool
	announced bool // this State sent the greeting itself (Enable, Announce), not Resume
	supports  supports
	mergeKeys map[string]bool
	claims    map[string]*sessClaim // session claims (ClaimSession)
	msdp      msdpState             // msdp.go
	quiet     bool                  // SetQuiet
	// seq counts the messages received; heard is the count at which each name (lower case) last came
	seq   uint64
	heard map[string]uint64
}

// New returns an empty State.
func New(o Options) *State {
	if o.MergeKeys == nil {
		o.MergeKeys = DefaultMergeKeys
	}
	return &State{o: o, sessions: map[string]*sess{}, claims: map[string]func(Message){}}
}

func (s *State) sess(id string) *sess {
	x := s.sessions[id]
	if x == nil {
		x = &sess{tree: map[string]any{}, mergeKeys: map[string]bool{}}
		for _, k := range s.o.MergeKeys {
			x.mergeKeys[k] = true
		}
		s.sessions[id] = x
	}
	return x
}

// Drop forgets a session (its tree, supports and merge keys).
func (s *State) Drop(session string) { delete(s.sessions, session) }

// Rename moves a session's GMCP state (its tree, negotiation, supports, merge keys and claims) to
// newName: clients that key sessions by world name call it when the world is renamed while
// connected. State newName had is replaced.
func (s *State) Rename(session, newName string) {
	if x, ok := s.sessions[session]; ok && session != newName {
		delete(s.sessions, session)
		s.sessions[newName] = x
	}
}

// AddMergeKeys makes the named packages merge instead of replace on that session (Mudlet's setMergeTables).
func (s *State) AddMergeKeys(session string, keys ...string) {
	x := s.sess(session)
	for _, k := range keys {
		x.mergeKeys[k] = true
	}
}

// Enable marks GMCP negotiated: it sends Core.Hello and Core.Supports.Set and raises gmcp.enabled.
func (s *State) Enable(session string) error {
	s.sess(session).enabled = true
	if err := s.greet(session); err != nil {
		return err
	}
	s.emit(session, EventEnabled)
	return nil
}

// greet sends Core.Hello and Core.Supports.Set.
func (s *State) greet(session string) error {
	if err := s.hello(session); err != nil {
		return err
	}
	return s.send(session, "Core.Supports.Set", s.Supports(session))
}

func (s *State) hello(session string) error {
	s.sess(session).announced = true
	return s.send(session, "Core.Hello", map[string]string{"client": s.o.Client, "version": s.o.Version})
}

// Announce greets the game again on a session that is on, withdrawing the named packages
// (Core.Supports.Remove) between Core.Hello and Core.Supports.Set so that the game takes them as
// asked for anew. A game may have lost the first greeting (it accepted the connection before it was
// ready to read it), or hold what a process before a /restart asked for and so answer nothing to the
// same list. The order matters: a second Core.Hello is a new client to a game, which forgets what
// the old one had without a word; withdrawn ahead of it, the game would tell the player that the
// client dropped those packages (for GNext: that its screens were closed).
func (s *State) Announce(session string, withdraw ...string) error {
	if !s.Enabled(session) {
		return ErrNotEnabled
	}
	if err := s.hello(session); err != nil {
		return err
	}
	if len(withdraw) > 0 {
		if err := s.send(session, "Core.Supports.Remove", withdraw); err != nil {
			return err
		}
	}
	return s.send(session, "Core.Supports.Set", s.Supports(session))
}

// Announced reports whether this State greeted the game itself: false for a session another holds
// (Resume), which must send it no greeting of its own.
func (s *State) Announced(session string) bool {
	x := s.sessions[session]
	return x != nil && x.enabled && x.announced
}

// Resume marks GMCP on for a session whose negotiation happened before this State existed (a
// connection carried across /restart): nothing is sent and gmcp.enabled is raised.
func (s *State) Resume(session string) {
	x := s.sess(session)
	if x.enabled {
		return
	}
	x.enabled = true
	s.emit(session, EventEnabled)
}

// SetSender sets the Sender after construction, for owners that create the State before the
// connection layer that sends (session.Manager).
func (s *State) SetSender(snd Sender) { s.o.Sender = snd }

// SetEmitter sets the Emitter after construction (the event bus).
func (s *State) SetEmitter(e Emitter) { s.o.Emitter = e }

// Disable marks GMCP off for a session (connection closed or option refused). The tree is kept.
func (s *State) Disable(session string) {
	x := s.sess(session)
	x.msdp.vars = nil
	if !x.enabled {
		return
	}
	x.enabled, x.announced = false, false
	s.emit(session, EventDisabled)
}

// Enabled reports whether GMCP is on for a session.
func (s *State) Enabled(session string) bool {
	x := s.sessions[session]
	return x != nil && x.enabled
}

// Feed takes one received GMCP payload ("Package.Name data") exactly as the subnegotiation carried it.
// The data is decoded as Mudlet does; on success the tree is updated, a claimed handler is called and
// gmcp.<Level> events are raised for every level. When the data does not decode, the previous value is
// kept, nothing is raised and the error is returned.
func (s *State) Feed(session string, payload []byte) (Message, error) {
	name, data := Split(payload)
	if name == "" {
		return Message{}, ErrBadName
	}
	v, err := Decode(data)
	if err != nil {
		return Message{}, fmt.Errorf("gmcp: could not decode %s, previous value kept: %w", name, err)
	}
	x := s.sess(session)
	path := strings.Split(name, ".")
	x.set(path, v, x.mergeKeys[name])
	x.seq++
	if x.heard == nil {
		x.heard = map[string]uint64{}
	}
	x.heard[strings.ToLower(name)] = x.seq
	raw, _ := json.Marshal(v)
	m := Message{Session: session, Package: name, Data: raw, Bare: len(bytes.TrimSpace(data)) == 0}
	if h := s.claimFor(session, name); h != nil {
		h(m)
	}
	for _, fn := range s.observers {
		fn(m)
	}
	full := "gmcp." + name
	// the listener gets the message's own body after its name: the tree may hold a newer one by the
	// time a handler reads it
	var body any
	if s.o.Emitter != nil && !m.Bare {
		_ = json.Unmarshal(raw, &body)
	}
	var ev strings.Builder
	ev.WriteString("gmcp")
	for _, p := range path {
		ev.WriteString("." + p)
		s.emit(session, ev.String(), full, body)
	}
	return m, nil
}

// Seq is how many messages a session has received: a mark to give Replayed later.
func (s *State) Seq(session string) uint64 {
	if x := s.sessions[session]; x != nil {
		return x.seq
	}
	return 0
}

// Replayed reports whether what the tree holds under name arrived before the mark, with nothing of
// that name (or under it) since: a package that started at the mark is looking at old news.
func (s *State) Replayed(session, name string, mark uint64) bool {
	x := s.sessions[session]
	if x == nil {
		return false
	}
	name = strings.ToLower(name)
	old := false
	for n, at := range x.heard {
		if n == name || strings.HasPrefix(n, name+".") {
			if at > mark {
				return false
			}
			old = true
		}
	}
	return old
}

// Observe calls fn with every message of every session, after the claimed handler. It claims
// nothing and lasts as long as the State.
func (s *State) Observe(fn func(Message)) { s.observers = append(s.observers, fn) }

// Split separates a payload into package name and data with Mudlet's rule: the separator is the first
// space when it comes before the first newline (or there is no newline), otherwise the first newline.
// Invalid UTF-8 is replaced and a leading byte order mark dropped first.
func Split(payload []byte) (name string, data []byte) {
	if !utf8.Valid(payload) {
		payload = []byte(strings.ToValidUTF8(string(payload), "�"))
	}
	payload = bytes.TrimPrefix(payload, []byte("\xEF\xBB\xBF"))
	nl := bytes.IndexByte(payload, '\n')
	sp := bytes.IndexByte(payload, ' ')
	sep := nl
	if (sp != -1 && sp < nl) || nl == -1 {
		sep = sp
	}
	if sep == -1 {
		return string(payload), nil
	}
	return string(payload[:sep]), payload[sep+1:]
}

// Decode turns message data into a value as Mudlet does: an empty or whitespace-only body is an empty
// object; CR and LF are removed and ESC is escaped before JSON decoding; numbers keep their exact text.
// Anything that is not exactly one JSON value is an error.
func Decode(data []byte) (any, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, nil
	}
	clean := make([]byte, 0, len(data))
	for _, c := range data {
		switch c {
		case '\r', '\n':
		case 0x1B:
			clean = append(clean, `\u001B`...)
		default:
			clean = append(clean, c)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(clean))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data after the JSON value")
	}
	return v, nil
}

// SetQuiet holds back a session's events while old messages are taken in (a game taken up again):
// the tree, the observers and the built-in claims still see each message, and no event is raised.
func (s *State) SetQuiet(session string, on bool) { s.sess(session).quiet = on }

// Quiet reports whether the session's events are held back.
func (s *State) Quiet(session string) bool {
	x := s.sessions[session]
	return x != nil && x.quiet
}

func (s *State) emit(session, name string, args ...any) {
	if s.o.Emitter != nil && !s.Quiet(session) {
		s.o.Emitter.Emit(session, name, args...)
	}
}

// Send sends "Package.Name data" to the game. data is marshalled as JSON; a json.RawMessage is sent as
// is after checking it is valid; nil sends the name alone.
func (s *State) Send(session, pkg string, data any) error {
	if !validName(pkg) {
		return ErrBadName
	}
	if !s.Enabled(session) {
		return ErrNotEnabled
	}
	return s.send(session, pkg, data)
}

// SendRaw sends a payload exactly as given ("Package.Name data"), as Mudlet's sendGMCP does.
func (s *State) SendRaw(session, payload string) error {
	name, _ := Split([]byte(payload))
	if !validName(name) {
		return ErrBadName
	}
	if !s.Enabled(session) {
		return ErrNotEnabled
	}
	if s.o.Sender == nil {
		return ErrNotEnabled
	}
	return s.o.Sender.SendGMCP(session, []byte(payload))
}

func (s *State) send(session, pkg string, data any) error {
	if s.o.Sender == nil {
		return ErrNotEnabled
	}
	p := []byte(pkg)
	switch d := data.(type) {
	case nil:
	case json.RawMessage:
		if !json.Valid(d) {
			return fmt.Errorf("gmcp: %s: data is not valid JSON", pkg)
		}
		p = append(append(p, ' '), d...)
	default:
		b, err := json.Marshal(d)
		if err != nil {
			return fmt.Errorf("gmcp: %s: %w", pkg, err)
		}
		p = append(append(p, ' '), b...)
	}
	return s.o.Sender.SendGMCP(session, p)
}

func validName(n string) bool {
	if n == "" || strings.ContainsAny(n, " \t\r\n") || strings.HasPrefix(n, ".") || strings.HasSuffix(n, ".") {
		return false
	}
	return !strings.Contains(n, "..")
}

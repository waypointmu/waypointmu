// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// gplus.go: the ext.head feature gplus (docs/design/05-forwarding.md, "GMCP+ through a relay").
// A relay passes a game's GMCP+ session to its rendering clients; each draws, installs the game's
// packages with its own consent, and talks to the game through the relay's gnext mux. The relay
// never installs, runs or asks about a package for a display.
//
//	to the engine:  gplus.join {session, caps}   this display presents the session
//	                gplus.leave {session}
//	                gplus.send {session, pkg, data}   a GNext message for the game
//	                gplus.fetch {session, id, version, manifest, offset}   (with id)
//	to the head:    gplus.open {session}   (re)start: drop what was held, then attach
//	                gplus.msg {session, pkg, data}
//	                gplus.close {session, reason}
//	                gplus.blob {reqId, total, offset, data, plain, error}
//
// Joining, sending and fetching need an operator. What a display may send is the mux's list
// (subscriptions, commands, package state, support reports); it reaches the game and nothing else,
// and never counts as anything typed at the relay.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/waypointmu/gmcpkg"

	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// FeatGPlus is the feature.
const FeatGPlus = "gplus"

// Message types.
const (
	TGPlusJoin  = "gplus.join"
	TGPlusLeave = "gplus.leave"
	TGPlusSend  = "gplus.send"
	TGPlusFetch = "gplus.fetch"
	TGPlusOpen  = "gplus.open"
	TGPlusMsg   = "gplus.msg"
	TGPlusClose = "gplus.close"
	TGPlusBlob  = "gplus.blob"
)

// KeyGPlus is the hub message key a Link delivers GPlusOpen, GPlusData and GPlusClose under.
const KeyGPlus = "gplus"

const (
	blobChunk     = 192 << 10
	fetchPerMin   = 32
	maxJoins      = 64
	fetchDeadline = 2 * time.Minute
)

// GPlusFrame is every gplus message to or from a display but the fetch pair.
type GPlusFrame struct {
	V       int             `json:"v"`
	T       string          `json:"t"`
	Session string          `json:"session"`
	Pkg     string          `json:"pkg,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	Caps    *mux.Caps       `json:"caps,omitempty"`
	Reason  string          `json:"reason,omitempty"`
}

// GPlusFetchMsg is gplus.fetch.
type GPlusFetchMsg struct {
	V        int    `json:"v"`
	T        string `json:"t"`
	Session  string `json:"session"`
	ID       string `json:"pkgId"`
	Version  string `json:"version"`
	Manifest string `json:"manifest"`
	Offset   int    `json:"offset,omitempty"`
}

// GPlusBlobMsg is gplus.blob.
type GPlusBlobMsg struct {
	V     int    `json:"v"`
	T     string `json:"t"`
	ReqID string `json:"reqId"`
	Total int    `json:"total"`
	Off   int    `json:"offset"`
	Data  []byte `json:"data,omitempty"`
	Plain bool   `json:"plain,omitempty"`
	Err   string `json:"error,omitempty"`
}

// GPlusHost serves feature gplus for an engine that holds game connections.
type GPlusHost struct {
	// Mux is the engine's GNext multiplexer; it is used on the loop only (required).
	Mux *mux.Mux
	// Session is the mux session of one of the engine's SWP sessions, on the loop; ok is false when
	// it is not connected, hidden from p, or takes no GMCP+ (required).
	Session func(p wire.Peer, id string) (name string, ok bool)
	// HTTP overrides the client offered archives are fetched with.
	HTTP *http.Client
}

// ghead is what a Head holds for the feature (guarded by Head.mu).
type ghead struct {
	joins   map[string]mux.Caps // SWP session -> what was joined, for a restart's carry
	names   map[string]string   // SWP session -> mux session
	blobKey string              // the archive held for this head
	blob    []byte
	plain   bool
	busy    bool
	window  time.Time
	fetches int
}

// gport is one display's end of one session in the mux.
type gport struct {
	r       *Head
	session string
}

func (g gport) send(t, pkg string, data json.RawMessage, reason string) {
	g.r.p.Send(GPlusFrame{V: proto.Version, T: t, Session: g.session, Pkg: pkg, Data: data, Reason: reason})
}

func (g gport) Open()                                    { g.send(TGPlusOpen, "", nil, "") }
func (g gport) Message(pkg string, data json.RawMessage) { g.send(TGPlusMsg, pkg, data, "") }
func (g gport) Close(reason string)                      { g.send(TGPlusClose, "", nil, reason) }

// gplusJoin joins on the loop.
func (s *Server) gplusJoin(r *Head, p wire.Peer, session string, caps mux.Caps) {
	h := s.GPlus
	name, ok := h.Session(p, session)
	port := gport{r: r, session: session}
	if !ok {
		port.Close("not available")
		return
	}
	r.mu.Lock()
	if r.g.joins == nil {
		r.g.joins, r.g.names = map[string]mux.Caps{}, map[string]string{}
	}
	if _, had := r.g.joins[session]; !had && len(r.g.joins) >= maxJoins {
		r.mu.Unlock()
		port.Close("too many sessions")
		return
	}
	for id, n := range r.g.names {
		if n == name && id != session { // the world's earlier session
			delete(r.g.names, id)
			delete(r.g.joins, id)
		}
	}
	r.g.joins[session], r.g.names[session] = caps, name
	r.mu.Unlock()
	if err := h.Mux.Join(name, string(r.id), port, caps); err != nil {
		port.Close(err.Error())
	}
}

// gplusName is the mux session of a session this head joined, as the engine names it now. A world
// renamed while a display is attached is a new mux name for the same SWP session, so the name is
// resolved from the session id at each use and the one held is refreshed; a name held from the join
// would send every later message to a session the mux no longer knows. On the loop.
func (s *Server) gplusName(r *Head, session string) (string, bool) {
	r.mu.Lock()
	held, joined := r.g.names[session]
	r.mu.Unlock()
	if !joined {
		return "", false
	}
	name, ok := s.GPlus.Session(r.p, session)
	if !ok || name == held {
		return held, true // not resolvable now (the connection ended): the join's name, for a leave
	}
	r.mu.Lock()
	r.g.names[session] = name
	r.mu.Unlock()
	return name, true
}

// handleGPlus serves gplus.* frames from p (on p's reader goroutine).
func (s *Server) handleGPlus(r *Head, p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	switch t {
	case TGPlusJoin, TGPlusLeave, TGPlusSend, TGPlusFetch:
	default:
		return false, nil
	}
	if !r.Has(FeatGPlus) || s.GPlus == nil {
		return true, unagreed(t)
	}
	if RoleOf(p) < head.Operator {
		return true, wire.Errf(proto.ErrForbidden, "this device is paired as a viewer: "+t+" needs operator")
	}
	if t == TGPlusFetch {
		var m GPlusFetchMsg
		if json.Unmarshal(raw, &m) != nil || m.Session == "" || m.ID == "" || len(m.ID) > 256 || m.Offset < 0 || reqID == "" {
			return true, bad(t)
		}
		s.Post(func() { s.gplusFetch(r, reqID, m) })
		return true, nil
	}
	var m GPlusFrame
	if json.Unmarshal(raw, &m) != nil || m.Session == "" || len(m.Session) > 256 || len(m.Pkg) > 128 || len(m.Data) > mux.MaxMessage {
		return true, bad(t)
	}
	switch t {
	case TGPlusJoin:
		if m.Caps == nil {
			return true, bad(t)
		}
		caps := *m.Caps
		s.Post(func() { s.gplusJoin(r, p, m.Session, caps) })
	case TGPlusLeave:
		s.Post(func() {
			if name, ok := s.gplusName(r, m.Session); ok {
				r.mu.Lock()
				delete(r.g.names, m.Session)
				delete(r.g.joins, m.Session)
				r.mu.Unlock()
				s.GPlus.Mux.Leave(name, string(r.id))
			}
		})
	case TGPlusSend:
		s.Post(func() {
			if name, ok := s.gplusName(r, m.Session); ok {
				_ = s.GPlus.Mux.Send(name, string(r.id), m.Pkg, m.Data) // refusals and drops are the mux's
			}
		})
	}
	return true, nil
}

// gplusFetch answers one chunk of an offered archive, fetching it first when it is not held. On
// the loop; the fetch runs off it.
func (s *Server) gplusFetch(r *Head, reqID string, m GPlusFetchMsg) {
	reply := func(b GPlusBlobMsg) {
		b.V, b.T, b.ReqID = proto.Version, TGPlusBlob, reqID
		r.p.Send(b)
	}
	fail := func(err error) { reply(GPlusBlobMsg{Err: err.Error()}) }
	name, ok := s.gplusName(r, m.Session)
	if !ok {
		fail(errors.New("this display has not joined the session"))
		return
	}
	offer, err := s.GPlus.Mux.Fetch(name, string(r.id), m.ID, m.Version, m.Manifest)
	if err != nil {
		fail(err)
		return
	}
	host, _, _ := s.GPlus.Mux.Game(name)
	key := name + "\x00" + offer.Manifest + "\x00" + offer.URL
	chunk := func(data []byte, plain bool) {
		if m.Offset > len(data) {
			fail(errors.New("past the end"))
			return
		}
		reply(GPlusBlobMsg{Total: len(data), Off: m.Offset, Data: data[m.Offset:min(len(data), m.Offset+blobChunk)], Plain: plain})
		if m.Offset+blobChunk >= len(data) {
			r.mu.Lock()
			r.g.blob, r.g.blobKey = nil, "" // passed on: nothing is kept here
			r.mu.Unlock()
		}
	}
	r.mu.Lock()
	if r.g.blobKey == key {
		data, plain := r.g.blob, r.g.plain
		r.mu.Unlock()
		chunk(data, plain)
		return
	}
	if now := time.Now(); now.Sub(r.g.window) > time.Minute {
		r.g.window, r.g.fetches = now, 0
	}
	r.g.fetches++
	if r.g.busy || r.g.fetches > fetchPerMin || m.Offset != 0 {
		r.mu.Unlock()
		fail(errors.New("the relay is busy fetching for this display; try again"))
		return
	}
	r.g.busy = true
	r.mu.Unlock()
	client := s.GPlus.HTTP
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), fetchDeadline)
		defer cancel()
		data, plain, err := mpkg.FetchOfferVia(ctx, client, host, gmcpkg.Offer{ID: offer.ID, Version: offer.Version,
			Manifest: offer.Manifest, SHA256: offer.SHA256, Size: int(offer.Size), URL: offer.URL})
		r.mu.Lock()
		r.g.busy = false
		if err == nil {
			r.g.blob, r.g.blobKey, r.g.plain = data, key, plain
		}
		r.mu.Unlock()
		if err != nil {
			fail(err)
			return
		}
		chunk(data, plain)
	}()
}

// ---- the head side ----

// GPlusOpen, GPlusData and GPlusClose are what a Link delivers of a joined session.
type (
	GPlusOpen struct{ Session string }
	GPlusData struct {
		Session, Pkg string
		Data         json.RawMessage
	}
	GPlusClose struct{ Session, Reason string }
)

// gplusIn delivers a gplus frame from the engine. Only joined sessions are heard.
func (l *Link) gplusIn(t string, raw []byte) {
	var m GPlusFrame
	if json.Unmarshal(raw, &m) != nil || m.Session == "" {
		return
	}
	l.mu.Lock()
	_, joined := l.joins[m.Session]
	l.mu.Unlock()
	if !joined {
		return
	}
	var p any
	switch t {
	case TGPlusOpen:
		p = GPlusOpen{Session: m.Session}
	case TGPlusMsg:
		p = GPlusData{Session: m.Session, Pkg: m.Pkg, Data: m.Data}
	case TGPlusClose:
		p = GPlusClose{Session: m.Session, Reason: m.Reason}
	}
	l.deliver(head.Message{Class: head.Reply, Session: m.Session, Key: KeyGPlus, Payload: p})
}

// GPlusJoin says this display presents a session's GMCP+: now if the engine can pass it on, and
// again after every reconnect or resume until GPlusLeave. caps is what this display draws. Saying
// the same again does nothing: a join restarts the session's stream.
func (l *Link) GPlusJoin(session string, caps mux.Caps) {
	l.mu.Lock()
	if l.joins == nil {
		l.joins = map[string]mux.Caps{}
	}
	if old, ok := l.joins[session]; ok && l.sent[session] && reflect.DeepEqual(old, caps) {
		l.mu.Unlock()
		return
	}
	l.joins[session] = caps
	send := l.c != nil && !l.suspended && containsStr(l.agreed, FeatGPlus)
	if send {
		l.sentJoin(session)
	}
	l.mu.Unlock()
	if send {
		l.raw(TGPlusJoin, GPlusFrame{Session: session, Caps: &caps})
	}
}

// GPlusLeave ends it.
func (l *Link) GPlusLeave(session string) {
	l.mu.Lock()
	_, was := l.joins[session]
	delete(l.joins, session)
	delete(l.sent, session)
	send := was && l.c != nil && containsStr(l.agreed, FeatGPlus)
	l.mu.Unlock()
	if send {
		l.raw(TGPlusLeave, GPlusFrame{Session: session})
	}
}

// sentJoin notes a join sent on this connection (l.mu held).
func (l *Link) sentJoin(session string) {
	if l.sent == nil {
		l.sent = map[string]bool{}
	}
	l.sent[session] = true
}

// rejoinGPlus joins again after a connect or resume what this connection was not asked for yet.
func (l *Link) rejoinGPlus() {
	l.mu.Lock()
	joins := map[string]mux.Caps{}
	if l.c != nil && !l.suspended && containsStr(l.agreed, FeatGPlus) {
		for s, c := range l.joins {
			if _, known := l.sessions[s]; known && !l.sent[s] {
				joins[s] = c
				l.sentJoin(s)
			}
		}
	}
	l.mu.Unlock()
	for s, c := range joins {
		l.raw(TGPlusJoin, GPlusFrame{Session: s, Caps: &c})
	}
}

// closedGPlus tells the display its GMCP+ sessions went quiet (suspended, or the link was lost).
func (l *Link) closedGPlus(reason string) {
	l.mu.Lock()
	clear(l.sent)
	var ms []head.Message
	for s := range l.joins {
		ms = append(ms, head.Message{Class: head.Reply, Session: s, Key: KeyGPlus, Payload: GPlusClose{Session: s, Reason: reason}})
	}
	l.mu.Unlock()
	l.deliver(ms...)
}

// GPlusSend sends a joined session's GNext message to the game.
func (l *Link) GPlusSend(session, pkg string, data []byte) error {
	if why := l.usable(session); why != "" {
		return errors.New(why)
	}
	if len(data) > mux.MaxMessage || !json.Valid(data) {
		return errors.New("the message is too large or not JSON")
	}
	l.raw(TGPlusSend, GPlusFrame{Session: session, Pkg: pkg, Data: data})
	return nil
}

// GPlusFetch has the engine fetch an offered archive of a joined session. The caller checks the
// bytes against the offer (mpkg.CheckOffered).
func (l *Link) GPlusFetch(ctx context.Context, session string, o gmcpkg.Offer) ([]byte, bool, error) {
	l.mu.Lock()
	c, ok := l.c, containsStr(l.agreed, FeatGPlus)
	l.mu.Unlock()
	if c == nil || !ok {
		return nil, false, errors.New("not connected to a relay that passes GMCP+ on")
	}
	var out []byte
	for {
		v, err := c.RawRequest(ctx, TGPlusFetch, fields(GPlusFetchMsg{Session: session, ID: o.ID, Version: o.Version,
			Manifest: o.Manifest, Offset: len(out)}))
		if err != nil {
			return nil, false, err
		}
		e, isExt := v.(wire.Ext)
		var b GPlusBlobMsg
		if !isExt || e.T != TGPlusBlob || json.Unmarshal(e.Raw, &b) != nil {
			return nil, false, errors.New("the relay answered something else")
		}
		if b.Err != "" {
			return nil, false, errors.New(b.Err)
		}
		if b.Total < 0 || b.Total > mpkg.MaxOffered || b.Off != len(out) || len(out)+len(b.Data) > b.Total ||
			len(b.Data) == 0 && len(out) < b.Total {
			return nil, false, errors.New("the relay sent a broken archive")
		}
		out = append(out, b.Data...)
		fetch.Progressed(ctx, len(out))
		if len(out) >= b.Total {
			return out, b.Plain, nil
		}
	}
}

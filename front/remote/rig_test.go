// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/tlsutil"
	"github.com/waypointmu/waypointmu/swp/wire"
	"github.com/waypointmu/waypointmu/ui"
)

// engine is a fake engine: a loop with a hub, sessions with a seq ring, and an SWP backend that
// serves ext.head through Server.
type engine struct {
	t    *testing.T
	loop *core.Loop
	hub  *head.Hub
	srv  *Server

	mu       sync.Mutex
	resizes  []string // "session CxR", every swp resize the engine heard
	sessions map[string]*fsession
	order    []string
	inputs   []head.Input
	snap     ui.Snapshot
	resyncs  int
	// extra, if set, sees ext frames ext.head does not handle (gmcp.send in local_test.go)
	extra func(p wire.Peer, t, reqID string, raw []byte) bool
}

type fsession struct {
	info     proto.SessionInfo
	entries  []proto.Line
	attached map[uint64]wire.Peer
}

func newEngine(t *testing.T) *engine {
	e := &engine{t: t, sessions: map[string]*fsession{}}
	e.loop = core.NewLoop(core.LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = e.loop.Run(ctx); close(done) }()
	t.Cleanup(func() { e.loop.Close(); cancel(); <-done })
	e.on(func() {
		e.hub = head.NewHub(e.loop, 1, head.Options{
			Snapshot: func(head.Info) []head.Message {
				e.mu.Lock()
				defer e.mu.Unlock()
				return []head.Message{{Class: head.Reply, Payload: e.snap.Clone()}}
			},
			OnInput: func(_ head.Info, in head.Input) {
				e.mu.Lock()
				e.inputs = append(e.inputs, in)
				e.mu.Unlock()
			},
		})
	})
	e.srv = &Server{
		Post: func(f func()) { e.loop.Post(1, f) },
		Hub:  func() *head.Hub { return e.hub },
		DetachAll: func(p wire.Peer) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.resyncs++
			for _, s := range e.sessions {
				delete(s.attached, p.ID())
			}
		},
	}
	return e
}

func (e *engine) on(f func()) {
	e.t.Helper()
	if err := e.loop.Do(context.Background(), f); err != nil {
		e.t.Fatal(err)
	}
}

func (e *engine) addSession(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sessions[id] = &fsession{info: proto.SessionInfo{ID: id, Name: id, Host: "h", Port: 1, State: proto.StateConnected},
		attached: map[uint64]wire.Peer{}}
	e.order = append(e.order, id)
}

// line appends a game line to a session and sends it to the attached peers.
func (e *engine) line(id, text, kind string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[id]
	l := proto.Line{V: 1, T: proto.TLine, Session: id, Seq: uint64(len(s.entries) + 1), Ts: time.Now().UnixMilli(),
		Kind: kind, Spans: []proto.Span{{S: text}}}
	s.entries = append(s.entries, l)
	s.info.LastSeq = l.Seq
	for _, p := range s.attached {
		p.Send(l)
	}
}

func (e *engine) inputsCopy() []head.Input {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]head.Input(nil), e.inputs...)
}

// ---- wire.Backend ----

func (e *engine) PeerJoined(p wire.Peer) []proto.SessionInfo { return e.List(p) }
func (e *engine) PeerLeft(p wire.Peer) {
	e.mu.Lock()
	for _, s := range e.sessions {
		delete(s.attached, p.ID())
	}
	e.mu.Unlock()
	e.srv.Left(p, "left")
}
func (e *engine) List(wire.Peer) []proto.SessionInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []proto.SessionInfo{}
	for _, id := range e.order {
		out = append(out, e.sessions[id].info)
	}
	return out
}
func (e *engine) Connect(context.Context, wire.Peer, wire.ConnectReq) (proto.SessionInfo, error) {
	return proto.SessionInfo{}, wire.Errf(proto.ErrBadRequest, "no")
}
func (e *engine) Disconnect(wire.Peer, string) error { return nil }
func (e *engine) Dismiss(wire.Peer, string) error    { return nil }
func (e *engine) Attach(p wire.Peer, req wire.AttachReq) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[req.Session]
	if s == nil {
		return wire.Errf(proto.ErrNoSuchSession, "no such session")
	}
	from := uint64(0)
	if req.Since != nil {
		from = *req.Since
	}
	p.Send(wire.AttachedMsg{V: 1, T: wire.TAttached, Session: req.Session, LastSeq: uint64(len(s.entries)), ReplayFrom: from + 1})
	var raws []json.RawMessage
	for _, l := range s.entries {
		if l.Seq > from {
			b, _ := json.Marshal(l)
			raws = append(raws, b)
		}
	}
	for len(raws) > 0 {
		n := min(len(raws), 100)
		p.Send(wire.BacklogMsg{V: 1, T: wire.TBacklog, Session: req.Session, Entries: raws[:n], Done: n == len(raws)})
		raws = raws[n:]
	}
	if len(s.entries) == 0 || s.entries[len(s.entries)-1].Seq <= from {
		p.Send(wire.BacklogMsg{V: 1, T: wire.TBacklog, Session: req.Session, Entries: []json.RawMessage{}, Done: true})
	}
	s.attached[p.ID()] = p
	return nil
}
func (e *engine) Detach(p wire.Peer, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.sessions[id]; s != nil {
		delete(s.attached, p.ID())
	}
	return nil
}
func (e *engine) Send(p wire.Peer, id, text string) error {
	e.line(id, text, proto.KindEcho)
	return nil
}
func (e *engine) Ack(wire.Peer, string, uint64) error { return nil }
func (e *engine) Resize(_ wire.Peer, session string, cols, rows int) error {
	e.mu.Lock()
	e.resizes = append(e.resizes, fmt.Sprintf("%s %dx%d", session, cols, rows))
	e.mu.Unlock()
	return nil
}
func (e *engine) ResizeNAWS(_ wire.Peer, session string, cols, rows, naws int) error {
	e.mu.Lock()
	e.resizes = append(e.resizes, fmt.Sprintf("%s %dx%d naws=%d", session, cols, rows, naws))
	e.mu.Unlock()
	return nil
}
func (e *engine) resizesCopy() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.resizes...)
}
func (e *engine) CapsChanged(wire.Peer)                      {}
func (e *engine) SendSecret(p wire.Peer, id, t string) error { return nil }

// WelcomeExt and HandleExt plug the extension in.
func (e *engine) WelcomeExt(p wire.Peer) (map[string]any, []string) {
	if w, ok := e.srv.Welcome(p); ok {
		return map[string]any{Name: w}, nil
	}
	return nil, nil
}
func (e *engine) HandleExt(p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	if ok, err := e.srv.HandleReq(p, t, reqID, raw); ok || err != nil {
		return ok, err
	}
	if e.extra != nil && e.extra(p, t, reqID, raw) {
		return true, nil
	}
	return false, nil
}

// ---- the SWP server ----

type rig struct {
	e    *engine
	as   *auth.Store
	ws   *wire.Server
	ts   *httptest.Server
	url  string
	fp   string
	conf wire.ServerConfig
}

func newRig(t *testing.T, tlsOn bool, mod func(*wire.ServerConfig)) *rig {
	t.Helper()
	as, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := newEngine(t)
	cfg := wire.ServerConfig{Backend: e, Auth: as, ServerName: "wpmu/test", Kind: proto.KindTFSquatterd}
	if mod != nil {
		mod(&cfg)
	}
	ws := wire.NewServer(cfg)
	r := &rig{e: e, as: as, ws: ws, conf: cfg}
	if tlsOn {
		cert, err := tlsutil.LoadOrCreate(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		fp := tlsutil.CertFingerprint(cert)
		r.ts = httptest.NewUnstartedServer(ws.Handler())
		r.ts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
		r.ts.StartTLS()
		r.fp = fp
		r.url = "wss" + strings.TrimPrefix(r.ts.URL, "https") + "/tfsp"
	} else {
		r.ts = httptest.NewServer(ws.Handler())
		r.url = "ws" + strings.TrimPrefix(r.ts.URL, "http") + "/tfsp"
	}
	t.Cleanup(func() { r.ts.Close(); ws.Close() })
	return r
}

func (r *rig) enrol(t *testing.T, key ed25519.PrivateKey, role, name string) {
	t.Helper()
	if _, err := r.as.PairRedeem("test", auth.NormalizeCode(r.pairCode(t, role)), auth.PublicKeyB64(key), name); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) pairCode(t *testing.T, role string) string {
	t.Helper()
	code, _, err := r.as.NewPairingRole(0, role)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// recorder is a sink that records what it is delivered.
type recorder struct {
	mu  sync.Mutex
	got []head.Message
}

func (r *recorder) ID() head.ID     { return "rec" }
func (r *recorder) Kind() head.Kind { return head.TUI }
func (r *recorder) Close(string)    {}
func (r *recorder) Deliver(b []head.Message) error {
	r.mu.Lock()
	r.got = append(r.got, b...)
	r.mu.Unlock()
	return nil
}
func (r *recorder) all() []head.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]head.Message(nil), r.got...)
}

// lineSeqs are the seqs of the entry lines of session id, in delivery order.
func (r *recorder) lineSeqs(id string) []uint64 {
	var out []uint64
	for _, m := range r.all() {
		if l, ok := m.Payload.(line.Line); ok && m.Class == head.Entry && m.Session == id {
			out = append(out, l.Seq)
		}
	}
	return out
}

func (r *recorder) lineTexts(id string) []string {
	var out []string
	for _, m := range r.all() {
		if l, ok := m.Payload.(line.Line); ok && m.Class == head.Entry && m.Session == id {
			var b strings.Builder
			for _, s := range l.Spans {
				b.WriteString(s.Text)
			}
			out = append(out, b.String())
		}
	}
	return out
}

func (r *recorder) lastLink() (Info, bool) {
	var in Info
	ok := false
	for _, m := range r.all() {
		if i, is := m.Payload.(Info); is {
			in, ok = i, true
		}
	}
	return in, ok
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func ctx5(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func (r *rig) link(t *testing.T, sink head.Head, role string, mod func(*LinkConfig)) *Link {
	t.Helper()
	key, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := LinkConfig{URL: r.url, InsecureLoopback: true, Key: key, DeviceName: "test head", Sink: sink,
		Fingerprint: r.fp}
	if mod != nil {
		mod(&cfg)
	}
	r.enrol(t, cfg.Key, role, cfg.DeviceName)
	l := NewLink(cfg)
	t.Cleanup(l.Close)
	return l
}

var _ = gui.Line{}

func authKey(t *testing.T) (ed25519.PrivateKey, error) {
	t.Helper()
	return auth.GenerateKey()
}

// cut drops the connections attached to session id (once one is attached).
func (r *rig) cut(t *testing.T, id string) {
	t.Helper()
	eventually(t, "a peer attached", func() bool {
		r.e.mu.Lock()
		defer r.e.mu.Unlock()
		return len(r.e.sessions[id].attached) > 0
	})
	r.e.mu.Lock()
	for _, p := range r.e.sessions[id].attached {
		p.Close("test: cut")
	}
	r.e.mu.Unlock()
}

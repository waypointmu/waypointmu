// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/tlsutil"
	"github.com/waypointmu/waypointmu/swp/wire"
	"github.com/waypointmu/waypointmu/ui"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
)

// ---- a fake engine: sessions with a seq ring, served over SWP with ext.head (as wpmu does) ----

type fakeEngine struct {
	t    *testing.T
	loop *core.Loop
	hub  *head.Hub
	srv  *remote.Server

	mu       sync.Mutex
	sessions map[string]*fsession
	order    []string
	sent     []string
	secrets  []string
	gmcpSent []string
	snap     ui.Snapshot
	inputs   []head.Input
	// connectFn answers a display's connect request (links_test.go); nil refuses it
	connectFn func(wire.ConnectReq) (proto.SessionInfo, error)
}

type fsession struct {
	info     proto.SessionInfo
	entries  []proto.Line
	attached map[uint64]wire.Peer
	oob      uint64 // seqs taken by GMCP entries (local_test.go)
}

func newFakeEngine(t *testing.T) *fakeEngine {
	e := &fakeEngine{t: t, sessions: map[string]*fsession{}, snap: ui.Snapshot{Trees: []ui.TreeSnapshot{}}}
	e.loop = core.NewLoop(core.LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = e.loop.Run(ctx); close(done) }()
	t.Cleanup(func() { e.loop.Close(); cancel(); <-done })
	if err := e.loop.Do(context.Background(), func() {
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
	}); err != nil {
		t.Fatal(err)
	}
	e.srv = &remote.Server{
		Post: func(f func()) { e.loop.Post(1, f) },
		Hub:  func() *head.Hub { return e.hub },
		DetachAll: func(p wire.Peer) {
			e.mu.Lock()
			defer e.mu.Unlock()
			for _, s := range e.sessions {
				delete(s.attached, p.ID())
			}
		},
	}
	return e
}

func (e *fakeEngine) addSession(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sessions[id] = &fsession{info: proto.SessionInfo{ID: id, Name: id, Host: "game", Port: 4000, State: proto.StateConnected},
		attached: map[uint64]wire.Peer{}}
	e.order = append(e.order, id)
}

func (e *fakeEngine) line(id, text, kind string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[id]
	l := proto.Line{V: 1, T: proto.TLine, Session: id, Seq: uint64(len(s.entries)) + s.oob + 1, Ts: time.Now().UnixMilli(),
		Kind: kind, Spans: []proto.Span{{S: text}}}
	s.entries = append(s.entries, l)
	s.info.LastSeq = l.Seq
	for _, p := range s.attached {
		p.Send(l)
	}
}

func (e *fakeEngine) PeerJoined(p wire.Peer) []proto.SessionInfo { return e.List(p) }
func (e *fakeEngine) PeerLeft(p wire.Peer) {
	e.mu.Lock()
	for _, s := range e.sessions {
		delete(s.attached, p.ID())
	}
	e.mu.Unlock()
	e.srv.Left(p, "left")
}
func (e *fakeEngine) List(wire.Peer) []proto.SessionInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []proto.SessionInfo{}
	for _, id := range e.order {
		out = append(out, e.sessions[id].info)
	}
	return out
}
func (e *fakeEngine) Connect(_ context.Context, _ wire.Peer, r wire.ConnectReq) (proto.SessionInfo, error) {
	if e.connectFn != nil {
		return e.connectFn(r)
	}
	return proto.SessionInfo{}, wire.Errf(proto.ErrBadRequest, "no")
}
func (e *fakeEngine) Disconnect(wire.Peer, string) error { return nil }
func (e *fakeEngine) Dismiss(wire.Peer, string) error    { return nil }
func (e *fakeEngine) Attach(p wire.Peer, req wire.AttachReq) error {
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
	p.Send(wire.BacklogMsg{V: 1, T: wire.TBacklog, Session: req.Session, Entries: append([]json.RawMessage{}, raws...), Done: true})
	s.attached[p.ID()] = p
	return nil
}
func (e *fakeEngine) Detach(p wire.Peer, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.sessions[id]; s != nil {
		delete(s.attached, p.ID())
	}
	return nil
}
func (e *fakeEngine) Send(_ wire.Peer, id, text string) error {
	e.mu.Lock()
	e.sent = append(e.sent, text)
	e.mu.Unlock()
	e.line(id, text, proto.KindEcho)
	return nil
}
func (e *fakeEngine) SendSecret(_ wire.Peer, _, text string) error {
	e.mu.Lock()
	e.secrets = append(e.secrets, text)
	e.mu.Unlock()
	return nil
}
func (e *fakeEngine) Ack(wire.Peer, string, uint64) error      { return nil }
func (e *fakeEngine) Resize(wire.Peer, string, int, int) error { return nil }
func (e *fakeEngine) CapsChanged(wire.Peer)                    {}
func (e *fakeEngine) WelcomeExt(p wire.Peer) (map[string]any, []string) {
	if w, ok := e.srv.Welcome(p); ok {
		return map[string]any{remote.Name: w}, nil
	}
	return nil, nil
}
func (e *fakeEngine) HandleExt(p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	if t == wire.TGmcpSend { // a display's GMCP for the game (local_test.go)
		var m wire.GmcpSendReq
		_ = json.Unmarshal(raw, &m)
		e.mu.Lock()
		e.gmcpSent = append(e.gmcpSent, m.Package+" "+string(m.Data))
		e.mu.Unlock()
		p.Send(map[string]any{"v": proto.Version, "t": wire.TOK, "reqId": reqID})
		return true, nil
	}
	return e.srv.HandleReq(p, t, reqID, raw)
}

type rig struct {
	e    *fakeEngine
	as   *auth.Store
	host string
	port int
	fp   string
	stop func() // closes the relay's listener (links_test.go)
}

func newRig(t *testing.T) *rig { return newRigWith(t, nil) }

// newRigWith is newRig with the relay's wire configuration adjusted (a holder id, for one).
func newRigWith(t *testing.T, mod func(*wire.ServerConfig)) *rig {
	t.Helper()
	as, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := newFakeEngine(t)
	wc := wire.ServerConfig{Backend: e, Auth: as, ServerName: "wpmu/test", Kind: proto.KindTFSquatterd, Path: remote.EnginePath}
	if mod != nil {
		mod(&wc)
	}
	cert, err := tlsutil.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wc.TLSBinding = []byte(tlsutil.CertFingerprint(cert))
	ws := wire.NewServer(wc)

	ts := httptest.NewUnstartedServer(ws.Handler())
	ts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	ts.StartTLS()
	t.Cleanup(func() { ts.Close(); ws.Close() })
	host, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
	p, _ := strconv.Atoi(port)
	return &rig{e: e, as: as, host: host, port: p, fp: tlsutil.CertFingerprint(cert), stop: func() { ws.Close(); ts.CloseClientConnections(); ts.Close() }}
}

func (r *rig) code(t *testing.T) string {
	t.Helper()
	c, _, err := r.as.NewPairingRole(0, "operator")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ---- the client side ----

type memConfig struct {
	mu  sync.Mutex
	sqs []config.Squatter
	set config.Settings
}

func (m *memConfig) Squatters() []config.Squatter {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]config.Squatter(nil), m.sqs...)
}
func (m *memConfig) SaveSquatter(q config.Squatter) (config.Squatter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sqs {
		if m.sqs[i].ID == q.ID {
			m.sqs[i] = q
			return q, nil
		}
	}
	m.sqs = append(m.sqs, q)
	return q, nil
}
func (m *memConfig) DeleteSquatter(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sqs {
		if m.sqs[i].ID == id {
			m.sqs = append(m.sqs[:i], m.sqs[i+1:]...)
			return nil
		}
	}
	return config.ErrNotFound
}
func (m *memConfig) Settings() config.Settings { return m.set }

type event struct {
	name string
	data any
}

type window struct {
	mu  sync.Mutex
	evs []event
}

func (w *window) emit(name string, data any) {
	w.mu.Lock()
	w.evs = append(w.evs, event{name, data})
	w.mu.Unlock()
}

func (w *window) all(name string) []any {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []any
	for _, e := range w.evs {
		if e.name == name {
			out = append(out, e.data)
		}
	}
	return out
}

func (w *window) text(session string) string {
	var b strings.Builder
	for _, d := range w.all("lines") {
		for _, l := range d.(gui.Lines) {
			if l.Session == session {
				b.WriteString(l.Text() + "\n")
			}
		}
	}
	return b.String()
}

func (w *window) session(id string) (engine.SessionInfo, bool) {
	var last engine.SessionInfo
	ok := false
	for _, d := range w.all("session") {
		if s := d.(SessionView); s.ID == id {
			last, ok = s.SessionInfo, true
		}
	}
	return last, ok
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func newService(t *testing.T, cfg *memConfig, w *window) *Service {
	s := New(Options{Config: cfg, Secrets: newMemory(), Emit: w.emit, AwayQuiet: 100 * time.Millisecond, AwayMax: 2 * time.Second})
	t.Cleanup(s.Close)
	return s
}

func TestPairAttachSuspendResume(t *testing.T) {
	r := newRig(t)
	r.e.addSession("live")
	r.e.line("live", "Welcome to the game", proto.KindGame)
	r.e.snap = ui.Snapshot{Trees: []ui.TreeSnapshot{{ID: "tool:live", Session: "live", Owner: "tool", Surface: ui.Surface{Kind: "pane"}, Root: &ui.Node{ID: "root", Widget: "box"}}}}
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)

	// one step: the code proves itself and the certificate, then the relay is pinned and connected
	pr, err := s.Pair(r.host, r.port, "home", r.code(t), "")
	if err != nil || pr.ID == "" {
		t.Fatalf("pair: %+v %v", pr, err)
	}
	sq := cfg.Squatters()
	if len(sq) != 1 || !sq[0].Paired || sq[0].Fingerprint != r.fp || sq[0].Kind != config.KindWPMU {
		t.Fatalf("stored %+v", sq)
	}
	id := Join(sq[0].ID, "live")
	eventually(t, "the session's text", func() bool { return strings.Contains(w.text(id), "Welcome to the game") })
	if in, ok := w.session(id); !ok || in.Link != "attached" || in.Via != sq[0].ID {
		t.Fatalf("session %+v", in)
	}
	eventually(t, "the tree, renamed and sourced", func() bool {
		for _, d := range w.all(gui.EvSnapshot) {
			if ss := d.(SourcedSnapshot); ss.Source == sq[0].ID {
				for _, tr := range ss.Trees {
					if tr.ID == Join(sq[0].ID, "tool:live") && tr.Session == id && tr.Source == sq[0].ID {
						return true
					}
				}
			}
		}
		return false
	})
	if l := s.List(); len(l) != 1 || l[0].State != SqConnected || l[0].Sessions != 1 {
		t.Fatalf("list %+v", l)
	}

	// typing reaches the game
	if err := s.SendLine(id, "say hi"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the echo", func() bool { return strings.Contains(w.text(id), "say hi") })

	// suspend: the session keeps running, nothing live arrives
	if n := s.Suspend(); n != 1 {
		t.Fatalf("suspend detached %d", n)
	}
	eventually(t, "the session shown detached", func() bool { in, _ := w.session(id); return in.Link == "detached" })
	r.e.line("live", "a dragon arrives", proto.KindGame)
	r.e.line("live", "the dragon leaves", proto.KindGame)
	time.Sleep(150 * time.Millisecond)
	if strings.Contains(w.text(id), "dragon") {
		t.Fatal("a suspended window got live text")
	}
	// resume: the replay and the summary
	if err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the replay", func() bool { return strings.Contains(w.text(id), "the dragon leaves") })
	eventually(t, "while you were away", func() bool { return len(w.all("away")) > 0 })
	items := w.all("away")[0].(map[string]any)["sessions"].([]AwayItem)
	if len(items) != 1 || items[0].Session != id || items[0].Unread != 2 || items[0].LastText != "the dragon leaves" {
		t.Fatalf("away %+v", items)
	}
	// nothing lost, nothing twice
	sb, err := s.Scrollback(id, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, l := range sb {
		texts = append(texts, l.Text())
	}
	if got := strings.Join(texts, "|"); got != "Welcome to the game|say hi|a dragon arrives|the dragon leaves" {
		t.Fatalf("scrollback %q", got)
	}
	if older, _ := s.Scrollback(id, sb[2].Seq, 1); len(older) != 1 || older[0].Text() != "say hi" {
		t.Fatalf("older %+v", older)
	}
	// acking clears the unread count
	if err := s.Ack(id, sb[len(sb)-1].Seq); err != nil {
		t.Fatal(err)
	}
	eventually(t, "unread cleared", func() bool { in, _ := w.session(id); return in.Unread == 0 })

	// a password prompt: the game turned echo off, the line goes as a secret
	r.e.mu.Lock()
	r.e.sessions["live"].info.RemoteEcho = true
	r.e.mu.Unlock()
	s.conn(sq[0].ID).mu.Lock()
	s.conn(sq[0].ID).sess["live"].info.RemoteEcho = true
	s.conn(sq[0].ID).mu.Unlock()
	_ = s.SendLine(id, "hunter2")
	eventually(t, "the secret", func() bool { r.e.mu.Lock(); defer r.e.mu.Unlock(); return len(r.e.secrets) == 1 })
	r.e.mu.Lock()
	for _, x := range r.e.sent {
		if x == "hunter2" {
			t.Error("a password went as an ordinary line")
		}
	}
	r.e.mu.Unlock()

	// remove: the sessions leave the window, the squatter is forgotten
	if err := s.Remove(sq[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Squatters()) != 0 || len(s.Sessions()) != 0 {
		t.Fatal("not removed")
	}
}

func TestPairWrongCode(t *testing.T) {
	r := newRig(t)
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	_ = r.code(t)
	if _, err := s.Pair(r.host, r.port, "x", "not-a-code", ""); !errors.Is(err, wire.ErrPairCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if len(cfg.Squatters()) != 0 {
		t.Fatal("a failed pairing was stored")
	}
	if _, err := s.Pair(r.host, r.port, "x", "", ""); err == nil {
		t.Fatal("no code accepted")
	}
	// the line /relay pair prints, pasted as the address
	if _, err := s.Pair(net.JoinHostPort(r.host, strconv.Itoa(r.port))+" "+r.code(t), 0, "", "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestStartReconnectsPairedAndLosesLink(t *testing.T) {
	r := newRig(t)
	r.e.addSession("w")
	r.e.line("w", "one", proto.KindGame)
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	if _, err := s.Pair(r.host, r.port, "h", r.code(t), ""); err != nil {
		t.Fatal(err)
	}
	s.Close()

	// a new run: the device key and the pin are kept, no code is needed
	sec := s.o.Secrets
	w2 := &window{}
	s2 := New(Options{Config: cfg, Secrets: sec, Emit: w2.emit})
	t.Cleanup(s2.Close)
	s2.Start()
	id := Join(cfg.Squatters()[0].ID, "w")
	eventually(t, "reattached on start", func() bool { return strings.Contains(w2.text(id), "one") })
}

// TestWorldNamesBecomeSessionIDs: wpmu names a world's trees and layout by the world, SWP by the
// session id; the window must get the id (its tab) in both.
func TestWorldNamesBecomeSessionIDs(t *testing.T) {
	w := &window{}
	s := New(Options{Config: &memConfig{}, Secrets: newMemory(), Emit: w.emit})
	c := &conn{s: s, pre: prefixer("sq1"), sess: map[string]*rsess{}}
	c.gh = gui.NewHead(gui.Options{Emit: gui.EmitFunc(c.emitGUI)})
	c.sessionState(proto.SessionInfo{ID: "gx-1", Name: "live", State: proto.StateConnected})
	_ = c.Deliver([]head.Message{
		{Class: head.Reply, Payload: ui.Snapshot{Trees: []ui.TreeSnapshot{{ID: "t1", Session: "live", Root: &ui.Node{ID: "r", Widget: "label"}}}}},
		{Class: head.State, Session: "live", Payload: gui.Layout{Session: "live", Trees: map[string]string{"main": "t1"}}},
	})
	snap, ls := c.gh.Model()
	if len(snap.Trees) != 1 || snap.Trees[0].Session != "@sq1/gx-1" || len(ls) != 1 || ls[0].Session != "@sq1/gx-1" {
		t.Fatalf("trees %+v layouts %+v", snap.Trees, ls)
	}
	// the engine connected the world again: the new session is the world's, not the ended one (a
	// package's windows were drawn in the dead tab, so the live one showed nothing)
	c.sessionState(proto.SessionInfo{ID: "gx-1", Name: "live", State: proto.StateEnded})
	c.sessionState(proto.SessionInfo{ID: "gx-2", Name: "live", State: proto.StateConnected})
	if got := c.sessionID("live"); got != "gx-2" {
		t.Fatalf("live is %s, want gx-2", got)
	}
	c.sessionState(proto.SessionInfo{ID: "gx-2", Name: "live", State: proto.StateEnded})
	if got := c.sessionID("live"); got != "gx-2" {
		t.Fatalf("with every session ended live is %s, want the newest, gx-2", got)
	}
}

func TestIDs(t *testing.T) {
	if !IsRemote("@sq1/live") || IsRemote("live") || IsRemote("@nope") {
		t.Fatal("IsRemote")
	}
	q, r, ok := Split("@sq1/a/b")
	if !ok || q != "sq1" || r != "a/b" {
		t.Fatal(q, r, ok)
	}
	p := prefixer("sq1")
	u := p.update(ui.Update{Tree: "t", Patches: []ui.Patch{{Op: ui.OpMount, Tree: "t", Session: "w"}}})
	if u.Tree != "@sq1/t" || u.Patches[0].Tree != "@sq1/t" || u.Patches[0].Session != "@sq1/w" {
		t.Fatalf("%+v", u)
	}
	l := p.layout(gui.Layout{Session: "w", Trees: map[string]string{"main": "t"}, FrameTree: "f"})
	if l.Session != "@sq1/w" || l.Trees["main"] != "@sq1/t" || l.FrameTree != "@sq1/f" {
		t.Fatalf("%+v", l)
	}
	b, _ := json.Marshal(sourced("sq1", ui.Snapshot{Trees: []ui.TreeSnapshot{{ID: "x"}}}))
	if !strings.Contains(string(b), `"source":"sq1"`) || !strings.Contains(string(b), `"id":"x"`) {
		t.Fatal(string(b))
	}
}

// TestLostFrameBecomesALostEvent: the relay's lost frame (or the bare close 4410) reaches the window as the
// "lost" event with the tab's session id and the frame.
func TestLostFrameBecomesALostEvent(t *testing.T) {
	w := &window{}
	s := New(Options{Config: &memConfig{}, Secrets: newMemory(), Emit: w.emit})
	c := &conn{s: s, pre: prefixer("sq1"), sess: map[string]*rsess{}}
	c.gh = gui.NewHead(gui.Options{Emit: gui.EmitFunc(c.emitGUI)})
	c.sessionState(proto.SessionInfo{ID: "gx-1", Name: "live", State: proto.StateConnected})
	_ = c.Deliver([]head.Message{
		{Class: head.Ephemeral, Session: "gx-1", Key: remote.KeyLost, Payload: remote.Lost{Session: "gx-1", Frame: []byte(`{"type":"lost","id":"gx-1","start":0,"end":20,"gap":"after"}`)}},
		{Class: head.Ephemeral, Session: "gx-1", Key: remote.KeyLost, Payload: remote.Lost{Session: "gx-1"}},
	})
	got := w.all("lost")
	if len(got) != 2 {
		t.Fatalf("lost events: %+v", got)
	}
	a := got[0].(map[string]any)
	f, _ := a["frame"].(map[string]any)
	if a["session"] != "@sq1/gx-1" || f["gap"] != "after" || f["end"] != float64(20) {
		t.Fatalf("with frame: %+v", a)
	}
	b := got[1].(map[string]any)
	if _, has := b["frame"]; b["session"] != "@sq1/gx-1" || has {
		t.Fatalf("bare close: %+v", b)
	}
}

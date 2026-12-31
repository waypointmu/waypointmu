// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/waypointmu/waypointmu/head/control"
	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// ServerConfig configures a Server. Zero durations/limits take defaults.
type ServerConfig struct {
	Backend    Backend
	Auth       *auth.Store
	ServerName string // e.g. "wpmu/0.5.0"
	Logger     *slog.Logger

	// Kind is announced in challenge/welcome ("" means "tf-squatterd").
	Kind string
	// Path is the WebSocket endpoint (default "/tfsp").
	Path string
	// ExtraFeatures are advertised in welcome in addition to the backend-derived ones.
	ExtraFeatures []string
	// Instance, if set, is announced in welcome.
	Instance string
	// HolderID, if set, is this holder's stable opaque id. It turns on feature "ids": announced in
	// welcome.features, and to a client that offered "ids" in hello.offer it sends welcome.holderId
	// and SessionInfo.WorldID/Temp and honours world.refId/fresh; to any other client none of
	// that is sent or honoured. A holder that has record ids but no stable id of its own adds
	// FeatureIDs to ExtraFeatures instead.
	HolderID string
	// UpdateAvailable, if set, is called for each welcome; a non-empty result is announced as
	// welcome.updateAvailable (the newest released version when it is newer than the running one).
	UpdateAvailable func() string
	// TLSBinding is the server's TLS certificate fingerprint (tlsutil format; nil without TLS). An
	// ssh-key login signs it together with the challenge, so a signature cannot be used on another server.
	TLSBinding []byte
	// PublicURL is the wss:// address clients use when a TLS proxy stands in front of the server, or
	// its certificate is one their system trusts. A client that verified the certificate may then
	// pair against this name instead of pinning (pake.go). Its path is served too.
	PublicURL string
	// TrustedProxies are the addresses whose X-Forwarded-For is believed, for the rate limit.
	TrustedProxies []netip.Prefix
	// Zlink announces feature "zlink" (zlink.go): a client that offers it gets compressed frames
	// above a size threshold. Off by default; a server without it is byte-identical on the wire.
	Zlink bool

	MaxClients   int           // authenticated clients (default 32)
	QueueLimit   int           // queued outbound frames before a client is dropped (default 1000)
	AuthTimeout  time.Duration // hello deadline (default 10s)
	WriteTimeout time.Duration // one blocked write (default 10s)
	PingInterval time.Duration // default 20s
	PongTimeout  time.Duration // default 60s
	// AccountPairing says, when it is asked, whether a device may now pair with the relay passphrase
	// (passphrase.go). Nil: never.
	AccountPairing func() (AccountPairing, bool)
}

const maxPreAuth = 64

// Server is the SWP WebSocket server.
type Server struct {
	cfg    ServerConfig
	log    *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc
	nextID atomic.Uint64

	mu       sync.Mutex
	closed   bool
	quiesced bool // a handover is under way: no new clients (carry.go)
	clients  map[uint64]*client
	preauth  int
	wg       sync.WaitGroup
	qn       chan struct{} // signalled whenever a goroutine parks
}

// NewServer builds a Server. Backend and Auth are required.
func NewServer(cfg ServerConfig) *Server {
	if cfg.MaxClients <= 0 {
		cfg.MaxClients = 32
	}
	if cfg.QueueLimit <= 0 {
		cfg.QueueLimit = 1000
	}
	if cfg.AuthTimeout <= 0 {
		cfg.AuthTimeout = 10 * time.Second
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = 20 * time.Second
	}
	if cfg.PongTimeout <= 0 {
		cfg.PongTimeout = 60 * time.Second
	}
	if cfg.Kind == "" {
		cfg.Kind = proto.KindTFSquatterd
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "wpmu/dev"
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(discard{}, nil))
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{cfg: cfg, log: log, ctx: ctx, cancel: cancel, clients: map[uint64]*client{}, qn: make(chan struct{}, 1)}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// Handler returns the HTTP handler serving the SWP endpoint.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	path := s.cfg.Path
	if path == "" {
		path = "/tfsp"
	}
	mux.HandleFunc(path, s.serveWS)
	if u, err := url.Parse(s.cfg.PublicURL); err == nil && u.Path != "" && u.Path != "/" && u.Path != path {
		mux.HandleFunc("GET "+u.Path, s.serveWS) // a proxy that does not strip its prefix
	}
	return mux
}

// NumClients returns the number of authenticated clients.
func (s *Server) NumClients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

// refuseLocked says why a newly authenticated client cannot join now ("" when it can). Call with mu.
func (s *Server) refuseLocked() (code, why string) {
	switch {
	case s.quiesced:
		return proto.ErrBusy, "the server is restarting; connect again in a moment"
	case s.closed:
		return proto.ErrBusy, "the server is shutting down"
	case len(s.clients) >= s.cfg.MaxClients:
		return proto.ErrRateLimited, "too many clients"
	}
	return "", ""
}

// Close drops every client and waits for their goroutines.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.wg.Wait()
}

// ---------------------------------------------------------------- client

type client struct {
	s    *Server
	id   uint64
	ws   *wsConn
	ctx  context.Context
	stop context.CancelFunc
	out  chan []byte

	devID, devName, role, user string
	product, label             string // hello.client (the application) and hello.label (the player's name for it)
	ext                        map[string]json.RawMessage
	offer                      []string
	ids                        bool // feature "ids" agreed (offered by the client, announced by the server)
	notices                    bool // feature "notices" agreed (notices.go)
	zlink                      bool // feature "zlink" agreed (zlink.go)

	mu       sync.Mutex
	caps     proto.Caps
	dropped  bool
	lastRecv time.Time
	joined   time.Time

	// quiescing for a handover to another process (carry.go)
	gmu      sync.Mutex
	pausing  bool
	rparked  bool
	wparked  bool
	resume   chan struct{} // closed by Resume
	pend     *wsMsg        // a message read but not dispatched when the reader stopped
	wake     chan struct{} // nudges an idle writer
	carried  bool          // exported: the connection now belongs to another process
	exported [][]byte      // the queued frames Export took out (Resume puts them back)

	// resync instead of drop (resync.go)
	rmu         sync.Mutex
	resyncFrame []byte
	resyncing   bool
}

type wsMsg struct {
	typ  websocket.MessageType
	data []byte
}

func (c *client) ID() uint64         { return c.id }
func (c *client) DeviceID() string   { return c.devID }
func (c *client) DeviceName() string { return c.devName }

// Role is the paired device's role: "viewer", "operator" or "admin". Devices
// paired before roles existed are "admin".
func (c *client) Role() string     { return c.role }
func (c *client) Caps() proto.Caps { c.mu.Lock(); defer c.mu.Unlock(); return c.caps }

// Ext returns what the client announced for the named extension in its hello (nil if nothing).
func (c *client) Ext(name string) json.RawMessage { return c.ext[name] }

// Product is the application the client said it is (hello.client).
func (c *client) Product() string { return c.product }

// Label is the name the player gave this client (hello.label), cleaned; "" when none.
func (c *client) Label() string { return c.label }

// Offer returns the names the client offered in hello.offer.
func (c *client) Offer() []string { return c.offer }

// IDs reports whether the client offered feature "ids" in hello.offer (the server also announces it).
func (c *client) IDs() bool { return c.ids }

// AgreedIDs reports whether p and its server agreed feature "ids": a Backend asks it before it
// fills SessionInfo.WorldID/Temp in a frame it builds itself, or honours World.RefID/Fresh.
func AgreedIDs(p Peer) bool {
	c, ok := p.(interface{ IDs() bool })
	return ok && c.IDs()
}

// stripIDs removes the record-id fields from a session frame for a client that did not agree "ids".
func stripIDs(msg any) any {
	clean := func(in proto.SessionInfo) proto.SessionInfo { in.WorldID, in.Temp = "", false; return in }
	switch m := msg.(type) {
	case SessionMsg:
		m.Session = clean(m.Session)
		return m
	case SessionListMsg:
		l := make([]proto.SessionInfo, len(m.Sessions))
		for i, in := range m.Sessions {
			l[i] = clean(in)
		}
		m.Sessions = l
		return m
	}
	return msg
}

func (c *client) Send(msg any) bool {
	if !c.ids {
		msg = stripIDs(msg)
	}
	if !c.notices { // an old peer sees exactly the stream it saw before
		var ok bool
		if msg, ok = stripControl(msg); !ok {
			return true
		}
	}
	b, err := json.Marshal(msg)
	if err != nil {
		c.s.log.Error("wire: marshal", "err", err)
		return false
	}
	return c.SendRaw(b)
}

func (c *client) SendRaw(frame []byte) bool {
	select {
	case <-c.ctx.Done():
		return false
	default:
	}
	// rmu orders sends against a resync (resync.go): nothing queued after the resync frame
	c.rmu.Lock()
	if c.resyncing {
		c.rmu.Unlock()
		return false
	}
	select {
	case c.out <- frame:
		c.rmu.Unlock()
		return true
	default:
	}
	if c.resyncFrame != nil {
		c.startResyncLocked()
		c.rmu.Unlock()
		return false
	}
	c.rmu.Unlock()
	c.Close("slow client: outbound queue full")
	return false
}

// Close drops the client (idempotent, non-blocking).
func (c *client) Close(reason string) {
	c.mu.Lock()
	if c.dropped {
		c.mu.Unlock()
		return
	}
	c.dropped = true
	c.mu.Unlock()
	c.s.log.Info("wire: dropping client", "device", c.devID, "reason", reason)
	c.stop()
	c.gmu.Lock()
	carried := c.carried
	c.gmu.Unlock()
	if carried {
		return // another process owns the connection: say nothing on it
	}
	go func() { _ = c.ws.Close(websocket.StatusPolicyViolation, truncate(reason, 100)) }()
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (c *client) touch() { c.mu.Lock(); c.lastRecv = time.Now(); c.mu.Unlock() }
func (c *client) idle() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Since(c.lastRecv)
}

// ---------------------------------------------------------------- handler

// clientIP is the address the rate limit counts: the peer's, or, when the peer is a trusted proxy,
// the last address in X-Forwarded-For that is not one.
func (s *Server) clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	trusted := func(ip string) bool {
		a, err := netip.ParseAddr(ip)
		return err == nil && slices.ContainsFunc(s.cfg.TrustedProxies, func(p netip.Prefix) bool { return p.Contains(a.Unmap()) })
	}
	if !trusted(h) {
		return h
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		h = a.Unmap().String()
		if !trusted(h) {
			break
		}
	}
	return h
}

func (s *Server) writeDirect(ctx context.Context, ws *wsConn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.WriteTimeout)
	defer cancel()
	return ws.Write(ctx, websocket.MessageText, b)
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.closed || s.preauth >= maxPreAuth {
		s.mu.Unlock()
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	s.preauth++
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	preauthDone := false
	endPreauth := func() {
		if !preauthDone {
			preauthDone = true
			s.mu.Lock()
			s.preauth--
			s.mu.Unlock()
		}
	}
	defer endPreauth()

	ws, err := acceptWS(w, r) // auth is by key, not origin
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(MaxPreAuthBytes)
	ctx, stop := context.WithCancel(s.ctx)
	defer stop()

	fail := func(code, msg string) {
		_ = s.writeDirect(ctx, ws, NewError("", code, msg))
		_ = ws.Close(websocket.StatusPolicyViolation, code)
	}

	// --- challenge / hello
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		fail(proto.ErrInternal, "entropy failure")
		return
	}
	if err := s.writeDirect(ctx, ws, Challenge{V: proto.Version, T: TChallenge, Nonce: base64.StdEncoding.EncodeToString(nonce), Server: s.cfg.ServerName, Kind: s.cfg.Kind, PairHost: s.cfg.PublicURL != ""}); err != nil {
		return
	}
	rctx, rcancel := context.WithTimeout(ctx, s.cfg.AuthTimeout)
	_, data, err := ws.Read(rctx)
	rcancel()
	if err != nil {
		return
	}
	env, err := proto.ParseEnvelope(data)
	if err == nil && env.T == TPairStart {
		s.servePair(ctx, ws, s.clientIP(r), r.Header.Get("Origin"), nonce, data, fail)
		return
	}
	if err != nil || env.T != THello {
		fail(proto.ErrAuthFailed, "expected hello")
		return
	}
	var hello Hello
	if err := json.Unmarshal(data, &hello); err != nil {
		fail(proto.ErrAuthFailed, "malformed hello")
		return
	}
	var dev auth.Device
	var userName string
	if hello.User != "" {
		// named-user login with an ssh key or a device key: a malformed key or signature is just a failed
		// attempt (it counts against the limiter)
		kb, _ := base64.StdEncoding.DecodeString(hello.SSHKey)
		sb, _ := base64.StdEncoding.DecodeString(hello.SSHSig)
		var p auth.Principal
		p, err = s.cfg.Auth.AuthenticateUser(s.clientIP(r), auth.UserRequest{User: hello.User, SSHKey: kb, SSHSig: sb,
			PublicKey: hello.PublicKey, Sig: hello.Sig, PairCode: hello.PairCode, DeviceName: hello.DeviceName}, nonce, s.cfg.TLSBinding)
		if err == nil {
			userName = p.User
			dev = auth.Device{DeviceID: auth.DeviceID([]byte(p.Fingerprint)), Name: p.User + " (" + hello.DeviceName + ")", Role: p.Role}
		}
	} else {
		dev, err = s.cfg.Auth.Authenticate(s.clientIP(r), auth.Request{PublicKey: hello.PublicKey, Sig: hello.Sig, DeviceName: hello.DeviceName}, nonce)
	}
	switch {
	case errors.Is(err, auth.ErrRateLimited):
		fail(proto.ErrRateLimited, "too many failed attempts, try again later")
		return
	case errors.Is(err, auth.ErrAuthFailed):
		s.log.Warn("wire: auth failed", "ip", s.clientIP(r))
		fail(proto.ErrAuthFailed, "authentication failed")
		return
	case err != nil:
		s.log.Error("wire: auth error", "err", err)
		fail(proto.ErrInternal, "internal error")
		return
	}

	// --- authenticated
	ws.SetReadLimit(MaxFrameBytes)
	c := &client{s: s, id: s.nextID.Add(1), ws: ws, ctx: ctx, stop: stop,
		out: make(chan []byte, s.cfg.QueueLimit), devID: dev.DeviceID, devName: dev.Name, role: roleOf(dev.Role), user: userName,
		product: hello.Client, label: control.CleanName(hello.Label),
		caps: proto.DefaultCaps(), lastRecv: time.Now(), joined: time.Now(), resume: make(chan struct{}), wake: make(chan struct{}, 1)}
	if hello.Caps != nil {
		c.caps = *hello.Caps
	}
	if len(hello.Ext) > 0 && len(hello.Ext) <= 16 {
		c.ext = hello.Ext
	}
	if len(hello.Offer) > 0 && len(hello.Offer) <= 64 {
		c.offer = hello.Offer
		c.ids = s.idsOn() && slices.Contains(hello.Offer, FeatureIDs)
		c.notices = s.noticesOn() && slices.Contains(hello.Offer, FeatureNotices)
		c.zlink = s.zlinkOn() && slices.Contains(hello.Offer, FeatureZlink)
	}
	s.mu.Lock()
	// A client whose handshake finishes while the server is handing its clients over (Quiesce, for a
	// restart) or closing cannot join: it is told "busy" and to connect again, not "rate_limited",
	// which means a lockout and was what it got before.
	if code, why := s.refuseLocked(); code != "" {
		s.mu.Unlock()
		fail(code, why)
		return
	}
	s.clients[c.id] = c
	s.mu.Unlock()
	endPreauth()

	infos := s.cfg.Backend.PeerJoined(c)
	defer func() {
		s.cfg.Backend.PeerLeft(c)
		s.mu.Lock()
		delete(s.clients, c.id)
		s.mu.Unlock()
	}()
	if infos == nil {
		infos = []proto.SessionInfo{}
	}
	upd := ""
	if s.cfg.UpdateAvailable != nil {
		upd = s.cfg.UpdateAvailable()
	}
	var wext map[string]any
	var wneg []string
	if ew, ok := s.cfg.Backend.(ExtWelcomer); ok {
		wext, wneg = ew.WelcomeExt(c)
	}
	holderID := ""
	if c.notices {
		wneg = append(wneg, FeatureNotices)
	}
	if c.zlink {
		wneg = append(wneg, FeatureZlink)
	}
	if c.ids {
		holderID = s.cfg.HolderID
		wneg = append(wneg, FeatureIDs)
	} else {
		infos = stripIDs(SessionListMsg{Sessions: infos}).(SessionListMsg).Sessions
	}
	if err := s.writeDirect(ctx, ws, Welcome{V: proto.Version, T: TWelcome, Server: s.cfg.ServerName, DeviceID: dev.DeviceID, Role: c.role, User: userName, Sessions: infos, Features: s.features(), Kind: s.cfg.Kind, Instance: s.cfg.Instance, UpdateAvailable: upd, Reload: s.reloadInfo(), Ext: wext, Negotiated: wneg, HolderID: holderID}); err != nil {
		c.Close("welcome write failed")
		return
	}
	s.log.Info("wire: client authenticated", "device", dev.DeviceID, "name", dev.Name, "ip", s.clientIP(r))

	var wwg sync.WaitGroup
	wwg.Go(func() { ; c.writeLoop() })
	c.readLoop()
	c.Close("closed")
	wwg.Wait()
}

func (c *client) writeLoop() {
	s := c.s
	ping := time.NewTicker(s.cfg.PingInterval)
	check := time.NewTicker(s.cfg.PongTimeout / 4)
	defer ping.Stop()
	defer check.Stop()
	write := func(b []byte) bool {
		ctx, cancel := context.WithTimeout(c.ctx, s.cfg.WriteTimeout)
		defer cancel()
		typ := websocket.MessageText
		if c.zlink {
			if z := zlinkEncode(b); z != nil {
				typ, b = websocket.MessageBinary, z
			}
		}
		if err := c.ws.Write(ctx, typ, b); err != nil {
			if c.ctx.Err() == nil {
				c.Close("write failed or timed out")
			}
			return false
		}
		return true
	}
	pingFrame, _ := json.Marshal(Simple(TPing))
	for {
		if c.isPausing() {
			// a handover: what is queued goes out first, so that nothing the client should see is left
			// behind, then the writer stands still until Resume (or until the connection is gone)
			if !c.flushQueued(write) {
				return
			}
			if !c.parkWriter() {
				return
			}
			continue
		}
		select {
		case <-c.ctx.Done():
			return
		case <-c.wake:
		case b := <-c.out:
			if c.staleFrame(b) {
				continue
			}
			if !write(b) {
				return
			}
		case <-ping.C:
			if c.isPausing() {
				continue
			}
			if !write(pingFrame) {
				return
			}
		case <-check.C:
			if c.idle() > s.cfg.PongTimeout && !c.isPausing() {
				c.Close("no pong")
				return
			}
		}
	}
}

// nextMsg returns the next message to dispatch: the one a handover interrupted, else the next one
// read. While a handover is in progress it parks instead of returning.
func (c *client) nextMsg() (websocket.MessageType, []byte, error) {
	for {
		c.gmu.Lock()
		if c.pend != nil && !c.pausing {
			m := c.pend
			c.pend = nil
			c.gmu.Unlock()
			return m.typ, m.data, nil
		}
		pausing := c.pausing
		c.gmu.Unlock()
		if pausing {
			if !c.parkReader() {
				return 0, nil, net.ErrClosed
			}
			continue
		}
		typ, data, err := c.ws.Read(c.ctx)
		if errors.Is(err, errWSPaused) {
			continue
		}
		if err != nil {
			return 0, nil, err
		}
		c.gmu.Lock()
		if c.pausing { // a message that arrived as the handover began: it is dispatched by whoever resumes
			c.pend = &wsMsg{typ, data}
			c.gmu.Unlock()
			continue
		}
		c.gmu.Unlock()
		return typ, data, nil
	}
}

func (c *client) readLoop() {
	s := c.s
	bad := 0
	for {
		typ, data, err := c.nextMsg()
		if err != nil {
			return
		}
		c.touch()
		if typ == websocket.MessageBinary && c.zlink {
			z, zerr := zlinkDecode(data, MaxFrameBytes)
			if zerr != nil {
				c.Close("bad compressed frame")
				return
			}
			typ, data = websocket.MessageText, z
		}
		if typ != websocket.MessageText {
			c.Close("binary frames not allowed")
			return
		}
		cf, known, err := DecodeClient(data)
		if err != nil {
			bad++
			s.replyErr(c, "", proto.ErrBadRequest, err.Error())
			if bad >= 20 {
				c.Close("too many malformed frames")
				return
			}
			continue
		}
		if !known {
			if !s.handleAccount(c, cf, data) && !s.handleReload(c, cf, data) && !s.handleNotices(c, cf, data) {
				s.dispatchExt(c, cf, data)
			}
			continue
		}
		bad = 0
		s.dispatch(c, cf)
	}
}

func (s *Server) replyErr(c *client, reqID, code, msg string) {
	c.Send(NewError(reqID, code, msg))
}

func (s *Server) fail(c *client, reqID string, err error) {
	if we, ok := errors.AsType[*ProtoError](err); ok {
		e := NewError(reqID, we.Code, we.Message)
		e.Data = we.Data
		c.Send(e)
		return
	}
	s.log.Error("wire: backend error", "err", err)
	s.replyErr(c, reqID, proto.ErrInternal, "internal error")
}

func (s *Server) dispatch(c *client, cf ClientFrame) {
	b := s.cfg.Backend
	var err error
	switch m := cf.Msg.(type) {
	case ConnectReq:
		if !c.ids { // a client that did not agree "ids" has no record ids to honour
			m.World.RefID, m.World.Fresh = "", false
			if m.World.Ref == "" && (m.World.Host == "" || m.World.Port < 1) {
				s.replyErr(c, cf.ID, proto.ErrBadRequest, "world.refId needs feature ids; send host and port")
				return
			}
		}
		var info proto.SessionInfo
		if info, err = b.Connect(c.ctx, c, m); err == nil {
			c.Send(SessionMsg{V: proto.Version, T: TSessionCreated, ReqID: cf.ID, Session: info})
		}
	case AttachReq:
		err = b.Attach(c, m)
	case SendReq:
		if m.NoEcho {
			if ss, ok := b.(SecretSender); ok {
				err = ss.SendSecret(c, m.Session, m.Text)
			} else {
				err = Errf(proto.ErrBadRequest, "noEcho is not supported by this daemon")
			}
		} else {
			err = b.Send(c, m.Session, m.Text)
		}
	case AckReq:
		err = b.Ack(c, m.Session, m.Seq)
	case ResizeReq:
		if nb, ok := b.(NAWSBackend); ok && m.NAWS > 0 {
			err = nb.ResizeNAWS(c, m.Session, m.Cols, m.Rows, m.NAWS)
		} else {
			err = b.Resize(c, m.Session, m.Cols, m.Rows)
		}
	case CapsReq:
		c.mu.Lock()
		c.caps = m.Caps
		c.mu.Unlock()
		b.CapsChanged(c)
	case SessionReq:
		switch cf.T {
		case TSessionDisc:
			err = b.Disconnect(c, m.Session)
		case TSessionDismiss:
			err = b.Dismiss(c, m.Session)
		case TDetach:
			err = b.Detach(c, m.Session)
		}
	default:
		switch cf.T {
		case TSessionList:
			sl := b.List(c)
			if sl == nil {
				sl = []proto.SessionInfo{}
			}
			c.Send(SessionListMsg{V: proto.Version, T: TSessionList, ReqID: cf.ID, Sessions: sl})
		case TPong:
		}
	}
	if err != nil {
		s.fail(c, cf.ID, err)
	}
}

// ExtBackend is optionally implemented by a Backend that handles message types
// beyond SWP v1 (the TFSP control.* and world.* families). It is called,
// on the client's read goroutine, for every authenticated frame whose type is
// not part of SWP v1. raw is the complete frame. handled=false means "not
// mine": the frame is ignored (SWP forward compatibility).
type ExtBackend interface {
	HandleExt(p Peer, t, reqID string, raw []byte) (handled bool, err error)
}

// Roled is implemented by peers that know their device role.
type Roled interface{ Role() string }

// Roles for paired devices.
const (
	RoleViewer   = "viewer"
	RoleOperator = "operator"
	RoleAdmin    = "admin"
)

// roleOf maps a stored role to a wire role: legacy devices (no role) are admins.
func roleOf(r string) string {
	switch r {
	case RoleViewer, RoleOperator, RoleAdmin:
		return r
	}
	return "owner"
}

func (s *Server) dispatchExt(c *client, cf ClientFrame, raw []byte) {
	eb, ok := s.cfg.Backend.(ExtBackend)
	if !ok {
		return
	}
	if _, err := eb.HandleExt(c, cf.T, cf.ID, raw); err != nil {
		s.fail(c, cf.ID, err)
	}
}

// SecretSender is optionally implemented by a Backend to support SendReq.NoEcho:
// deliver text to the game without recording, echoing or logging it.
type SecretSender interface {
	SendSecret(p Peer, session, text string) error
}

// features reports the optional protocol features this server's backend supports.
func (s *Server) features() []string {
	var f []string
	if _, ok := s.cfg.Backend.(SecretSender); ok {
		f = append(f, FeatureNoEcho)
	}
	if _, ok := s.cfg.Backend.(ReloadBackend); ok {
		f = append(f, FeatureReload)
	}
	if _, ok := s.cfg.Backend.(NoticeBackend); ok {
		f = append(f, FeatureNotices)
	}
	f = append(f, s.cfg.ExtraFeatures...)
	if s.cfg.Zlink && !slices.Contains(f, FeatureZlink) {
		f = append(f, FeatureZlink)
	}
	if s.cfg.HolderID != "" && !slices.Contains(f, FeatureIDs) {
		f = append(f, FeatureIDs)
	}
	return f
}

// zlinkOn reports whether feature "zlink" is announced by this server.
func (s *Server) zlinkOn() bool { return slices.Contains(s.features(), FeatureZlink) }

// Zlink reports whether the client agreed feature "zlink" (its frames may be compressed).
func (c *client) Zlink() bool { return c.zlink }

// idsOn reports whether feature "ids" is announced by this server.
func (s *Server) idsOn() bool { return slices.Contains(s.features(), FeatureIDs) }

// reloadInfo is the welcome's reload status, if the backend can reload.
func (s *Server) reloadInfo() *proto.ReloadStatus {
	if rb, ok := s.cfg.Backend.(ReloadBackend); ok {
		st := rb.ReloadStatus()
		return &st
	}
	return nil
}

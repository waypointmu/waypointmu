// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/line"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/certpin"
	"github.com/waypointmu/waypointmu/net/telnet"
	wsess "github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/tfe"
)

// session is one world connection with its own screen (a tab in the window). Loop-owned. The
// session id the window sees is the TF world name.
type session struct {
	relay bool // the connection goes through the hosted relay
	// kindPending: a relay has not yet shown what it connected, so nothing is said or saved
	kindPending bool
	plainAsk    string    // why a failure has to be asked about rather than retried plain (plain.go)
	nextNote    *gui.A11y // the /a11y annotation of the line being shown (showWorldLineKind takes it)
	e           *Engine
	world       tfe.WorldInfo
	worldID     string // the saved world (config) it was opened from, "" for a quick connect
	opts        tfe.ConnectOptions
	state       tfe.SockState
	conn        *gnet.Conn
	pump        *wsess.Pump
	w           *wsess.Writer
	cancel      context.CancelFunc
	dec         *line.Decoder
	out         *ring
	pend        string         // partial line (no newline yet)
	charset     string         // the charset chosen for this connection (/charset, wpmu.session setServerEncoding); a reconnect starts from the world's setting again
	charNote    string         // the charset line last said in the session ("UTF-8|negotiated"), so each change is said once
	loop        *gnet.Loopback // what scripts feed while the world is not connected (sessionhost.go)
	pendT       *time.Timer
	holdT       *time.Timer // shows the line the decoder carried over (mxp.go) when nothing more comes
	prompt      string
	promptSpans []gui.Span // the prompt with the game's colours
	addr        string
	numquiet    int

	started, ended time.Time
	lastRecv       time.Time
	lastSend       time.Time
	endReason      string
	endDetail      string
	unread         int
	acked          uint64
	lastText       string
	remoteEcho     bool
	old            oldStream // what a relay sends again or kept back (resume.go)
	// how far a relay's game has been seen, and the newest line of the screen by then (keep.go)
	relayPos       *gnet.Position
	relaySeq       uint64
	keepT          *time.Timer
	noKeep         bool // its saved world was deleted: nothing is written for it
	activeNotified bool
	cols, rows     int
	told           int             // the width the game was last told (NAWS)
	cap            *wsess.Capturer // quiet reads (capture.go)

	// what the window's world (or quick connect) asked for, kept across reconnects
	mxpOwn, puebloOwn string // auto | on | off; "" = the TF variable
	localEcho         string // this world's own echo of what is typed: on | off; "" = %kecho
	login             string // a login template ("" = TinyFugue's login hook)
	loginDelay        time.Duration
	gameTypeOwn       string // the world's game type ("" = detect)

	// gt is the connection's game-type detection (gametype.go); gtLast the result last published,
	// gtGen the version probe's generation
	// heard is set once the game has said anything, sent once anything but the window's size went to it
	// (tlsauto.go)
	heard, sent bool
	// own is the world as defined; world.Host, Port and SSL become those of what is connected to, whose kind
	// this is ("" = by world.SSL); toldKind once the player was told it (route.go)
	own      tfe.WorldInfo
	kind     string
	toldKind bool
	// detect: the kind is to be found out. tlsTried, wsTried: what the port was already asked; switched: the
	// connection was found by asking; offerTried: an advertised TLS port was checked
	detect, tlsTried, wsTried, switched, offerTried bool

	gt     *wsess.Detector
	gtLast wsess.GameType
	gtGen  int
}

func (s *session) id() string { return s.world.Name }
func (s *session) open() bool { return s.state == tfe.SockConnected }
func (s *session) dead() bool { return s.state >= tfe.SockZombie }
func (s *session) port() int  { p, _ := strconv.Atoi(s.world.Port); return p }
func (s *session) uiState() string {
	switch {
	case s.dead():
		return "ended"
	case s.open():
		return "connected"
	}
	return "connecting"
}

// SessionInfo is the window's view of a session (frontend contract: SessionInfo).
type SessionInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
	Port int    `json:"port"`
	TLS  bool   `json:"tls"`
	// Transport is the kind of connection: tls, wss, plain or ws.
	Transport  string `json:"transport"`
	State      string `json:"state"` // connecting | connected | ended
	StartedAt  int64  `json:"startedAt"`
	FirstSeq   uint64 `json:"firstSeq"`
	LastSeq    uint64 `json:"lastSeq"`
	Unread     int    `json:"unread"`
	Attached   int    `json:"attached"`
	RemoteEcho bool   `json:"remoteEcho"`
	Via        string `json:"via"`
	// ViaName is the name of the relay that holds the session (set with Link).
	ViaName string `json:"viaName,omitempty"`
	// Link is set for a session of another engine this window is attached to (internal/attach):
	// attached, detached (suspended) or unreachable.
	Link      string `json:"link,omitempty"`
	WorldID   string `json:"worldId,omitempty"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	EndReason string `json:"endReason,omitempty"`
	EndDetail string `json:"endDetail,omitempty"`
	LastText  string `json:"lastText,omitempty"`
	// Prompt is the game's current prompt: a window that loads after it arrived (a reload, a second window)
	// is not sent the "prompt" event again, so it reads it here.
	Prompt string `json:"prompt,omitempty"`
	// PromptSpans is the same prompt with the game's colours and styles.
	PromptSpans []gui.Span `json:"promptSpans,omitempty"`
	// Mudlet is set while the world runs Mudlet mode (its Lua has the Mudlet layer).
	Mudlet bool `json:"mudlet,omitempty"`
	// UTF8 and Charset are the connection's effective charset (negotiated, else the world's
	// encoding): the input bar offers emoji only in a UTF-8 world (waypointmu doc 18, A1).
	UTF8    bool   `json:"utf8"`
	Charset string `json:"charset"`
	// CharsetSource is how Charset was found: "negotiated" (TELNET CHARSET), "detected" (from the
	// bytes the game sent), "override" (the world's encoding setting), "chosen" (/charset for
	// this connection) or "default" (UTF-8, nothing found out yet).
	CharsetSource string `json:"charsetSource"`
	// Listening is set while this session holds the microphone (speech.go).
	Listening bool `json:"listening,omitempty"`
	// The game type (gametype.go): the world's or the player's choice, else what detection found.
	// GameFamily "mush" gives the session the MU* modules (the Object Editor). Absent until known.
	GameType           string  `json:"gameType,omitempty"`
	GameFamily         string  `json:"gameFamily,omitempty"`
	GameTypeName       string  `json:"gameTypeName,omitempty"`
	GameTypeSource     string  `json:"gameTypeSource,omitempty"`
	GameTypeConfidence float64 `json:"gameTypeConfidence,omitempty"`
	GameTypeSignal     string  `json:"gameTypeSignal,omitempty"`
	// GameTypeDetected is what detection found, also while a choice is in force.
	GameTypeDetected string `json:"gameTypeDetected,omitempty"`
}

func (s *session) info() SessionInfo {
	in := SessionInfo{
		ID: s.id(), Name: s.world.Name, Host: s.world.Host, Port: s.port(), TLS: s.world.SSL, Transport: s.transport(),
		State: s.uiState(), StartedAt: s.started.UnixMilli(), FirstSeq: s.out.first(), LastSeq: s.out.seq,
		Unread: s.unread, Attached: 1, RemoteEcho: s.remoteEcho, Via: s.via(), ViaName: s.viaName(), WorldID: s.worldID,
		EndReason: s.endReason, EndDetail: s.endDetail, LastText: s.lastText, Prompt: s.prompt, PromptSpans: s.promptSpans, Mudlet: s.e.isMudlet(s.id()),
		Listening: s.e.listening(s.id()),
	}
	in.Charset, in.CharsetSource = s.offlineCharset()
	in.UTF8 = in.Charset == "UTF-8"
	if s.conn != nil {
		in.UTF8, in.Charset, in.CharsetSource = s.conn.UTF8(), s.conn.Charset(), s.conn.CharsetSource()
	}
	if s.gt != nil {
		g := s.gt.Result()
		in.GameType, in.GameFamily, in.GameTypeName, in.GameTypeSource = g.Type, g.Family, g.Name, g.Source
		in.GameTypeConfidence, in.GameTypeSignal, in.GameTypeDetected = g.Confidence, g.Signal, g.Detected
	}
	if !s.ended.IsZero() {
		in.EndedAt = s.ended.UnixMilli()
	}
	return in
}

// publish tells the window the session changed.
func (e *Engine) publish(s *session) {
	e.emitEvent(s.id(), "session", "session", s.info())
}

// ---- connecting ----

// inboxCap is how many connection events wait for the loop before the reader stops taking more.
const inboxCap = 512

// sendQueueCap is how many writes wait for a connection before it is ended as stuck.
const sendQueueCap = 4096

// connect starts a connection to w (tf's opensock); progress arrives on the loop. A dead session
// of the same world is reused with its screen.
func (e *Engine) connect(w tfe.WorldInfo, o tfe.ConnectOptions) error {
	w.Charset = encodingSetting(w.Charset)
	old := e.sessions[w.Name]
	if old != nil && !old.dead() {
		return fmt.Errorf("socket to %s already exists", w.Name)
	}
	e.gm.Drop(w.Name)
	e.diagSecret(w.Password) // the diagnostics log never writes it
	now := e.o.Now()
	s := &session{e: e, world: w, own: w, opts: o, state: tfe.SockResolving, started: now, lastRecv: now, lastSend: now,
		cols: e.caps.Cols, rows: e.caps.Rows}
	if old != nil {
		s.out, s.worldID = old.out, old.worldID
		s.mxpOwn, s.puebloOwn, s.login, s.loginDelay = old.mxpOwn, old.puebloOwn, old.login, old.loginDelay
		s.localEcho = old.localEcho
		s.gameTypeOwn = old.gameTypeOwn
		s.relayPos, s.relaySeq = old.relayPos, old.relaySeq
		if old.keepT != nil {
			old.keepT.Stop()
		}
		for i, x := range e.order {
			if x == old {
				e.order[i] = s
			}
		}
		if e.fg == old {
			e.fg = s
		}
	} else {
		s.out = newRing(e.o.Scrollback)
		e.order = append(e.order, s)
	}
	if p, ok := e.pending[w.Name]; ok {
		s.worldID, s.mxpOwn, s.puebloOwn, s.localEcho = p.ID, p.Mxp, p.Pueblo, p.LocalEcho
		s.login, s.loginDelay = loginTemplate(p.LoginTemplate), time.Duration(p.LoginDelayMs)*time.Millisecond
		s.gameTypeOwn = p.GameType
		delete(e.pending, w.Name)
	}
	if o.Quiet && !o.NoLogin && w.Character != "" {
		s.numquiet = 25
	}
	s.dec = e.newDecoder(s)
	s.cap = e.newCapturer(s)
	e.gameTypeStart(s)
	e.sessions[w.Name] = s
	e.takeKept(s)
	// the window hears of the session before it is brought forward: a "foreground" event for a
	// session the window does not know yet is one it cannot show
	e.publish(s)
	cw := e.in.CurrentWorld()
	if o.Foreground || (!o.Background && (e.fg == nil || cw == "" || cw == e.fg.id())) {
		e.foreground(s, false)
	}
	// nothing is dialled until the client's extensions and the world's packages have started, so
	// that the hooks they register see this world open and connect (extstart.go)
	e.whenExtensionsReady(s, func() {
		e.worldEvent("world.opened", w.Name)
		e.dial(s, w)
	})
	return nil
}

// dial opens the connection of a session connect made. On the loop.
func (e *Engine) dial(s *session, w tfe.WorldInfo) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	s.cancel = cancel
	tr := &DialTrace{
		Try: func(addr string) {
			e.post(func() {
				if !s.dead() {
					s.state, s.addr = tfe.SockConnecting, addr
					e.fireWorld(s, tfe.HookEvent{Name: "PENDING", Args: []string{w.Name, addr}, World: w.Name})
				}
			})
		},
		Failed: func(addr, why string) {
			e.post(func() {
				if !s.dead() {
					e.fireWorld(s, tfe.HookEvent{Name: "ICONFAIL", Args: []string{w.Name, addr + ":", why}, World: w.Name})
				}
			})
		},
		Connected: func(addr string) { // the address that won the race (posted before the connection)
			e.post(func() {
				if !s.dead() {
					s.addr = addr
				}
			})
		},
	}
	newEnv := e.envMaker(s, w)
	tr.Resumed = func() {
		e.post(func() {
			if !s.dead() {
				s.opts.NoLogin = true
			}
		})
	}
	tr.Without = e.mxpWithout(s)
	tr.Tap = e.devtoolsTap(s.id())
	r, detect, routed := e.plan(w)
	dialer := e.o.Dialer
	plain := e.plainOnce[w.Name]
	delete(e.plainOnce, w.Name)
	if plain {
		// the player allowed it: straight to the game without encryption, and nothing else tried
		w.SSL, s.world.SSL, detect, routed = false, false, false, false
		s.tlsTried, s.wsTried = true, true
	} else {
		s.plainAsk = e.plainWhy(s, w)
	}
	if e.relayed(w.Name) {
		// the relay dials the game: no detection or endpoint race from here
		dialer, detect, routed, s.relay, s.kindPending = e.o.Relay, false, false, true, true
		if !plain {
			w, tr.Mode = e.relayTarget(w)
			s.world.Host, s.world.Port, s.world.SSL = w.Host, w.Port, w.SSL
		}
		tr.From = s.relayPos
		asked := tr.Mode != ""
		tr.Kind = func(kind string) { e.post(func() { e.relayKind(s, kind, asked) }) }
	}
	s.detect = detect
	if routed {
		cancel()
		if e.dialRoute(s, w, r, *tr, newEnv) {
			return
		}
		ctx, cancel = context.WithTimeout(context.Background(), 60*time.Second)
		s.cancel = cancel
	}
	env := newEnv()
	if w.SSL && !s.relay {
		tr.TLS = e.tlsCheck(w)
	}
	insecure := tr.TLS != nil && tr.TLS.Mode == certpin.ModeInsecure
	go func() {
		defer cancel()
		conn, err := dialer.Dial(ctx, w, env, tr)
		e.post(func() {
			if err == nil && insecure && !s.dead() {
				e.tlsInsecureNote(s)
			}
			e.connected(s, conn, err)
		})
	}()
}

func (s *session) via() string {
	if s.relay {
		return "relay"
	}
	return "direct"
}

func (s *session) viaName() string {
	if s.relay {
		return "the relay"
	}
	return ""
}

func (e *Engine) relayed(world string) bool {
	if e.o.Relay == nil {
		return false
	}
	via := e.vias[world]
	if via == "" && e.o.Via != nil {
		via = e.o.Via(world)
	}
	return via == "relay"
}

// endReason is the reason an error carries (a relay says why a game is over), else def.
func endReason(err error, def string) string {
	var r interface{ EndReason() string }
	if errors.As(err, &r) {
		return r.EndReason()
	}
	return def
}

// relayKind is the relay having reached the game: what kind of connection it is can be said and
// kept. On the loop.
func (e *Engine) relayKind(s *session, kind string, asked bool) {
	if s.dead() || !s.kindPending {
		return
	}
	s.kindPending = false
	if kind == "" && asked {
		// a held game taken up again: the relay did not say, and nothing is guessed or saved
		s.toldKind = true
		return
	}
	if kind != "" {
		s.kind, s.world.SSL = kind, Encrypted(kind)
		if kind == KindTLS && s.atOwnAddress() {
			e.host.UseTLS(s.id())
		}
	}
	e.sayKind(s)
	e.publish(s)
	e.rememberConn(s, kind == KindTLS)
}

// envMaker makes the telnet environment of each attempt to connect s to w: the world's encoding setting (auto,
// or the player's override) until the game negotiates a charset or its bytes show one, then a charset chosen
// for this connection on top of it.
func (e *Engine) envMaker(s *session, w tfe.WorldInfo) func() *telnet.Env {
	chosen := s.charset
	return func() *telnet.Env {
		env := e.connEnv()
		gnet.ApplyCharset(env, w.Charset)
		if chosen != "" {
			_ = gnet.SetEnvCharset(env, chosen)
		}
		return env
	}
}

// connEnv is the telnet environment of a new connection: terminal type, colours and the client's
// name.
func (e *Engine) connEnv() *telnet.Env {
	env := telnet.NewEnv()
	env.Do(func(i *telnet.EnvInfo) {
		i.TermName = "xterm-256color"
		i.Color256, i.TrueColor = true, true
		i.ClientName, i.ClientVer = WireName, e.o.Version
		i.ScreenReader = e.screenReader.Load()
	})
	return env
}

func (e *Engine) connected(s *session, conn *gnet.Conn, err error) {
	if s.dead() { // /dc while connecting
		if conn != nil {
			conn.Close()
		}
		return
	}
	if err != nil {
		e.connectFailed(s, err)
		return
	}
	w := s.world
	s.conn = conn
	e.devtoolsConnected(s)
	e.diagConnected(s)
	s.w = wsess.NewWriter(sendQueueCap, nil)
	s.state = tfe.SockConnected
	s.started = e.o.Now()
	s.resize()
	e.publish(s)
	if !s.kindPending {
		e.rememberConn(s, s.detect && s.kind == KindTLS)
	}
	e.fireWorld(s, tfe.HookEvent{Name: "CONNECT", Args: []string{w.Name}, World: w.Name})
	e.packagesConnect(w.Name)
	e.luaEvent(w.Name, "connect", map[string]any{"world": w.Name})
	e.worldEvent("world.connected", w.Name)
	e.fireWorld(s, tfe.HookEvent{Name: "WORLD_READY", Args: []string{w.Name}, World: w.Name})
	if len(s.nextKinds()) == 0 {
		e.sayKind(s)
	}
	if !s.opts.NoLogin && w.Character != "" && loginOn(e.in.Var("login")) {
		if s.login != "" {
			e.templateLogin(s)
		} else if w.Password != "" {
			handled := false
			e.withWorld(s, func() { handled = len(e.in.FireHookArgs("LOGIN", w.Name, w.Character, w.Password).Ran) > 0 })
			if !handled && e.o.DefaultLogin != "" {
				s.login = e.o.DefaultLogin
				if strings.Contains(w.Character, " ") { // as TinyFugue's own login quotes it
					s.login = strings.ReplaceAll(s.login, "{name}", `"{name}"`)
				}
				e.templateLogin(s)
				s.login = ""
			}
		}
	}
	s.pump = wsess.StartPump(e.loop, e.nextSource(), conn, inboxCap, e.deliver(s, conn), e.done)
	e.armProbe(s, conn)
}

func loginOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "no":
		return false
	}
	return true
}

func (e *Engine) connectFailed(s *session, err error) {
	name := s.world.Name
	s.endReason, s.endDetail = endReason(err, "connect_failed"), err.Error()
	e.zombie(s)
	var de *DialError
	if !errors.As(err, &de) {
		de = &DialError{Addr: s.world.Host + " " + s.world.Port, Why: err.Error()}
	}
	if de.Lookup {
		e.fireWorld(s, tfe.HookEvent{Name: "CONFAIL", World: name,
			Args:    []string{name, s.world.Host, s.world.Port + ":", de.Why},
			Message: "% Unable to connect to " + name + ": " + s.world.Host + " " + s.world.Port + ": " + de.Why, HasMsg: true})
		return
	}
	e.fireWorld(s, tfe.HookEvent{Name: "CONFAIL", Args: []string{name, de.Addr + ":", de.Why}, World: name})
	if de.Cert != nil {
		e.tlsRefused(s, de.Cert)
	}
	if s.plainAsk != "" && !s.relay && de.Cert == nil && !de.BadCert {
		e.askPlain(s)
	}
}

// fireWorld fires a hook on behalf of s's world.
func (e *Engine) fireWorld(s *session, ev tfe.HookEvent) *tfe.HookResult {
	if e.dt.Active() {
		args := make([]any, len(ev.Args))
		for i, a := range ev.Args {
			args[i] = a
		}
		e.dt.Event(s.id(), ev.Name, "tf", args...)
	}
	var r *tfe.HookResult
	e.withWorld(s, func() { r = e.in.FireHookEvent(ev) })
	return r
}

// withWorld runs f with the interpreter acting for s's world.
func (e *Engine) withWorld(s *session, f func()) {
	old, oldx := e.in.CurrentWorld(), e.xworld
	e.in.SetWorld(s.id())
	e.xworld = s.id()
	front := e.fg
	e.switches++
	defer func() {
		e.switches--
		e.restoreWorld(old, front)
		e.xworld = oldx
	}()
	f()
}

// restoreWorld ends a switch of world. A switch inside a run puts the context back; the
// outermost one hands over to what comes after the run, which is typed into the front, so a
// /fg run by a trigger or hook stays.
func (e *Engine) restoreWorld(old string, front *session) {
	if e.switches == 0 && e.fg != front {
		old = ""
		if e.fg != nil {
			old = e.fg.id()
		}
	}
	e.in.SetWorld(old)
}

// ---- the connection's events ----

func (e *Engine) onNet(s *session, ev gnet.Event) {
	switch m := ev.(type) {
	case gnet.Mark:
		e.onMark(s, m)
		return
	case gnet.Closed:
		e.dropReplay(s) // what ends the connection is now
	}
	if s.old.on {
		defer e.asOld(s)()
	}
	switch ev.(type) {
	case gnet.Text, gnet.Prompt, gnet.OptionChange, gnet.Message:
		s.heard = true
		e.sayKind(s)
	}
	switch x := ev.(type) {
	case gnet.Text:
		s.lastRecv = e.o.Now()
		s.feed(string(x.Data))
	case gnet.Prompt:
		s.promptEnd()
	case gnet.OptionChange:
		e.devtoolsEvent(s.id(), "telnet.option", "engine", devtools.OptionName(x.Opt), map[telnet.Side]string{telnet.Them: "them", telnet.Us: "us"}[x.Side], x.On)
		if x.Opt == telnet.OptGMCP && x.Side == telnet.Them {
			e.gmcpOption(s, x.On)
		}
		if x.Opt == telnet.OptEcho && x.Side == telnet.Them {
			e.in.SetLocalEcho(s.id(), !x.On) // the server echoes: password entry
			s.remoteEcho = x.On
			e.publish(s)
		}
	case gnet.Message:
		e.onMessage(s, x)
	case gnet.Closed:
		if s.dead() || s.conn == nil || s.state != tfe.SockConnected {
			return // not connected: a close held back while the port is asked for TLS
		}
		detail := ""
		if x.Err != nil {
			detail = x.Err.Error()
		}
		closed := func() {
			s.flushPartial()
			reason := endReason(x.Err, "remote_closed")
			e.lost(s, reason, detail)
			if s.plainAsk != "" && reason == "connect_failed" && relayNeedsPlain(detail) {
				e.needPlain(s, s.plainAsk)
			}
		}
		if k := s.nextKinds(); len(k) > 0 {
			e.probe(s, k, closed)
			return
		}
		closed()
	}
}

// lost ends a connection that was made.
func (e *Engine) lost(s *session, reason, detail string) {
	s.endReason, s.endDetail = reason, detail
	e.zombie(s)
	e.dt.Session(s.id()).Note("connection closed")
	e.devtoolsEvent(s.id(), "session.disconnected", "engine", s.id(), s.endDetail)
	e.speechClosed(s.id())
	e.fireWorld(s, tfe.HookEvent{Name: "DISCONNECT", Args: []string{s.id()}, World: s.id()})
	e.luaEvent(s.id(), "disconnect", map[string]any{"world": s.id()})
}

func (e *Engine) onMessage(s *session, m gnet.Message) {
	if m.Proto != "mxp" {
		e.devtoolsEvent(s.id(), m.Proto+"."+m.Name, "engine", m.Value)
	}
	switch m.Proto {
	case "mxp":
		e.mxpOption(s, m.Name)
	case "gmcp":
		if strings.EqualFold(m.Name, "Client.Secrets") {
			e.gameSecrets(s.id(), m.Raw)
		}
		if s.old.on {
			e.oldGMCP(s, m.Name, m.Raw)
			return
		}
		e.gmcpFeed(s, m.Name, m.Raw)
		e.providesMessage(s.id(), m.Name)
		e.gameTypeMessage(s, m.Proto, m.Name, m.Raw, m.Value)
		arg := m.Name
		if m.Raw != "" {
			arg += " " + m.Raw
		}
		e.withWorld(s, func() { e.in.FireHook("GMCP", arg) })
		e.emitOnce(s.id(), "gmcp", map[string]any{"session": s.id(), "package": m.Name, "data": m.Value})
	case "msdp":
		e.userWidgetSawName(s.id(), m.Name) // a rule may wait for a variable (HEALTH)
		if s.old.on {
			e.oldMSDP(s, m.Name, m.Value)
			return
		}
		e.withWorld(s, func() {
			e.gm.FeedMSDP(s.id(), m.Name, m.Value) // wpmu.msdp
			e.in.FireHook("MSDP", m.Name+"="+fmt.Sprint(m.Value))
		})
	case "mssp":
		if strings.EqualFold(m.Name, "SSL") || strings.EqualFold(m.Name, "TLS") {
			e.offeredTLS(s, fmt.Sprint(m.Value))
		}
		if !s.old.on {
			e.gameTypeMessage(s, m.Proto, m.Name, m.Raw, m.Value)
		}
	case "charset": // negotiated or detected: the input bar's emoji follow it
		e.charsetNotice(s)
		e.publish(s)
	}
}

// feed splits incoming text into lines and runs each through the pipeline.
func (s *session) feed(txt string) {
	s.old.pend = s.old.on
	s.pend += txt
	for {
		i := strings.IndexByte(s.pend, '\n')
		if i < 0 {
			break
		}
		ln := strings.TrimRight(s.pend[:i], "\r")
		s.pend = s.pend[i+1:]
		// a prompt stays until the player answers it or the game sends another, as in TinyFugue: a game that
		// prints a message while a program waits does not repeat the prompt after it
		s.e.showDecoded(s, s.e.decodeLines(s, ln))
	}
	if s.holdT != nil {
		s.holdT.Stop()
		s.holdT = nil
	}
	if s.pend == "" && s.dec.Pending() {
		e := s.e
		s.holdT = time.AfterFunc(e.in.PromptWait(), func() { // a line Pueblo's purehtml carried over
			e.post(func() { e.holdFlush(s) })
		})
	}
	if s.pendT != nil {
		s.pendT.Stop()
		s.pendT = nil
	}
	if s.pend != "" {
		e := s.e
		s.pendT = time.AfterFunc(e.in.PromptWait(), func() { // %prompt_wait
			e.post(func() {
				if s.pend != "" {
					s.promptEnd()
				}
			})
		})
	}
}

// setPrompt sets the prompt; spans, when given, are the prompt as the game coloured it (the window draws
// them in the input bar; the text alone is what scripts and TinyFugue's %prompt see).
func (s *session) setPrompt(text string, spans ...gui.Span) {
	if text != "" {
		s.numquiet = 0
	}
	if s.prompt == text && text == "" {
		return // clearing a prompt that is not there; a prompt that arrives again is a new prompt (/repeat -P steps)
	}
	changed := s.prompt != text || len(spans) != len(s.promptSpans)
	s.prompt = text
	s.promptSpans = spans
	s.e.in.SetPrompt(s.id(), text)
	if changed {
		s.e.emitEvent(s.id(), "prompt", "prompt", map[string]any{"session": s.id(), "text": text, "spans": spans})
	}
}

// promptEnd turns the partial line into a prompt (GA/EOR/timeout). Text the decoder carried over
// from earlier lines (Pueblo's purehtml mode) is part of the prompt, and is one with no partial
// line after it.
func (s *session) promptEnd() {
	if s.holdT != nil {
		s.holdT.Stop()
		s.holdT = nil
	}
	if s.old.pend && !s.old.on { // a prompt that came with a replay, ended by the clock
		defer s.e.asOld(s)()
	}
	var d decoded
	switch {
	case s.pend != "":
		raw := strings.TrimRight(s.pend, "\r")
		s.pend = ""
		active := s.dec.MXP() || s.dec.Pueblo()
		d = s.e.decodeResult(s, s.dec.DecodePrompt(raw), active)
	case s.dec.Pending():
		d = s.e.decodeResult(s, s.dec.Flush(), true)
	default:
		return
	}
	if len(d.lines) != 1 || len(d.clears) > 0 { // markup that broke, cleared or swallowed the prompt: show it as lines
		s.e.showDecoded(s, d)
		return
	}
	ls := d.lines
	plain := spansText(ls[0])
	s.e.withWorld(s, func() {
		if s.old.on {
			s.setPrompt(plain, ls[0]...)
			return
		}
		if r := s.e.in.FireHookArgs("PROMPT", plain); r.Count == 0 {
			s.setPrompt(plain, ls[0]...)
		}
	})
}

// flushPartial shows any partial line (at disconnect).
func (s *session) flushPartial() {
	if s.holdT != nil {
		s.holdT.Stop()
		s.holdT = nil
	}
	if s.pend != "" {
		ln := s.pend
		s.pend = ""
		s.e.showDecoded(s, s.e.decodeLines(s, ln))
	}
	s.e.holdFlush(s)
	s.prompt, s.promptSpans = "", nil
}

// processLine is the pipeline for one line received from a world: TF's triggers and gags, then
// Lua's and JS's (decision C14), attributes, display, history. The line goes through the world's
// line sequencer (contexts.go): TF in the TF context, the scripts in the world's context, display
// here; a line fed while another is being handled waits for it.
func (e *Engine) processLine(s *session, spans []gui.Span) {
	plain := spansText(spans)
	if s.old.on { // not for a quiet read or a probe: they wait for what the game says now
		e.userWidgetText(s, plain)
		e.ctx.lines.Push(s.id(), &lineIn{s: s, spans: spans, plain: plain, old: true}, e.freeze(s, 0))
		return
	}
	if e.captureOffer(s, spans) {
		return // a quiet read's line, before anything else sees it (capture.go)
	}
	if e.gameTypeLine(s, plain) {
		return // the game-type probe's answer (gametype.go)
	}
	e.userWidgetText(s, plain) // text rules of the widgets (widgetset)
	e.ctx.lines.Push(s.id(), &lineIn{s: s, spans: spans, plain: plain}, e.freeze(s, 0))
}

// showAfter shows the lines a script wrote while a game line was handled, after it.
func (e *Engine) showAfter(s *session, after [][]proto.Span) {
	for _, a := range after {
		e.echoSpans(s, a)
	}
}

// isQuiet is tf's is_quiet: whether this line of a quiet login is hidden.
func (s *session) isQuiet(ln string) bool {
	if s.numquiet == 0 {
		return false
	}
	s.numquiet--
	if strings.HasPrefix(ln, "Use the WHO command") || ln == "### end of messages ###" {
		s.numquiet = 0
	}
	return true
}

func (e *Engine) showWorldLine(s *session, spans []gui.Span, plain string, res *tfe.LineResult) {
	e.showWorldLineKind(s, gui.KindGame, spans, plain, res)
}

// showWorldLineKind is tf's world_output for a line of the given kind (TF's own messages about a
// world, such as "% Connected", go there as system lines).
func (e *Engine) showWorldLineKind(s *session, kind string, spans []gui.Span, plain string, res *tfe.LineResult) {
	attrs, noActive := "", false
	if res != nil {
		if res.NoHistory {
			attrs += "G"
		}
		if res.NoLog {
			attrs += "L"
		}
		noActive = res.NoActivity
	}
	bg := s != e.fg
	if bg && s.unread == 0 && !noActive {
		e.withWorld(s, func() { e.in.FireHookArgs("PREACTIVITY", s.id()) })
	}
	note := s.nextNote
	s.nextNote = nil
	e.show(s, gui.Line{Kind: kind, Spans: spans, A11y: note})
	e.in.RecordWorldLineStyled(s.id(), plain, attrs, slices.Clone(spans))
	if bg {
		if noActive {
			s.unread = max(s.unread-1, 0)
		}
		if s.unread > 0 && !s.activeNotified {
			s.activeNotified = true
			e.withWorld(s, func() { e.in.FireHookArgs("ACTIVITY", s.id()) })
		}
		e.withWorld(s, func() { e.in.FireHookArgs("BGTEXT", s.id()) })
		if res != nil && res.Count > 0 {
			e.withWorld(s, func() { e.in.FireHookArgs("BGTRIG", s.id(), plain) })
		}
	}
}

// ---- writing ----

func (s *session) write(f func(*gnet.Conn) error) error {
	if s.conn == nil || !s.open() {
		return errors.New("not connected")
	}
	if s.e.old() {
		return nil // nothing is sent in answer to what was replayed
	}
	conn := s.conn
	s.sent = true // resize, which is not the player's data, puts this back
	err := s.w.Do(func() error { return f(conn) })
	if errors.Is(err, wsess.ErrQueueFull) {
		s.endReason, s.endDetail = "send_queue_full", "the game is not reading"
		conn.Close()
	}
	return err
}

func (s *session) sendLine(text string) error {
	s.lastSend = s.e.o.Now()
	if err := s.write(func(c *gnet.Conn) error { return c.SendLine(text) }); err != nil {
		return err
	}
	s.e.gameTypeSent(s, text)
	s.setPrompt("") // answered
	return nil
}

func (s *session) sendProto(proto, name string, value any) error {
	if proto == "gmcp" && gnext.IsRelayName(name) { // the game's wire: reserved for a relay and its displays (SPEC.2 2.1.4)
		return gnext.ErrRelayName
	}
	if s.conn == nil || !s.open() {
		return errors.New("not connected")
	}
	if !s.conn.HasProto(proto) {
		return errors.New(proto + ": protocol not available")
	}
	return s.write(func(c *gnet.Conn) error { return c.SendProto(proto, name, value) })
}

// resize tells the game the window's size (NAWS). The width is TinyFugue's: %wrapsize when %wrap is
// on and %wrapsize is set (/wrap N, /set wrapsize=N), else the window's columns (NAWSWidth).
func (s *session) resize() {
	if s.conn != nil && s.cols > 0 && s.rows > 0 {
		cols, rows := s.nawsCols(), s.rows
		s.told = cols
		sent := s.sent
		_ = s.write(func(c *gnet.Conn) error { c.Resize(cols, rows); return nil })
		s.sent = sent
	}
}

// nawsCols is the width the game is told for the window's size now.
func (s *session) nawsCols() int { return s.e.in.NAWSWidth(s.cols) }

// retell sends the size again when a change of %wrap or %wrapsize moved the width the game is told.
func (s *session) retell() {
	if s.conn != nil && s.cols > 0 && s.rows > 0 && s.nawsCols() != s.told {
		s.resize()
	}
}

// close releases the socket's resources.
func (s *session) close() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.pendT != nil {
		s.pendT.Stop()
	}
	if s.conn != nil {
		s.conn.Close()
	}
	if w := s.w; w != nil {
		go w.Close()
	}
}

// zombie ends the connection but keeps the session (tf's zombiesock): its tab stays with the
// output until the window dismisses it.
func (e *Engine) zombie(s *session) {
	if s.dead() {
		return
	}
	s.state = tfe.SockZombie
	s.ended = e.o.Now()
	if s.endReason == "" {
		s.endReason = "closed"
	}
	e.diagEnded(s)
	if s.cap != nil {
		s.cap.End() // running and queued quiet reads fail
	}
	s.close()
	e.gplusClose(s.id())
	e.gm.Drop(s.id())
	e.publish(s)
	// A temporary world in front stays, with its history (/recall), until another comes to the
	// front or its tab is closed, as in TF.
	if s != e.fg {
		e.in.WorldClosed(s.id())
	}
}

// forget removes an ended session (the window dismissed its tab).
func (e *Engine) forget(s *session) {
	if !s.dead() {
		return
	}
	delete(e.sessions, s.id())
	e.ctx.lines.Forget(s.id())
	e.ctx.mirrors.Forget(s.id())
	for i, x := range e.order {
		if x == s {
			e.order = append(e.order[:i], e.order[i+1:]...)
			break
		}
	}
	if e.fg == s {
		e.fg = nil
		e.emitEvent("", "foreground", "foreground", map[string]any{"session": ""})
	}
	e.emitOnce(s.id(), "session-removed", map[string]any{"id": s.id()})
	e.in.WorldClosed(s.id())
}

// foreground brings s to the front (nil: the console).
func (e *Engine) foreground(s *session, quiet bool) {
	if e.fg == s {
		return
	}
	old := e.fg
	e.fg = s
	e.statusDirty = true // the status bar shows the new foreground world's fields
	name := ""
	if s != nil {
		name = s.id()
		s.unread, s.activeNotified = 0, false
		e.publish(s)
	}
	e.hub.SetView(e.gh.ID(), name)
	e.menuFocus(name) // its world menus show, another world's hide (menus.go)
	if e.xworld == "" {
		e.in.SetWorld(name) // TF's current world is the foreground one for typed commands (/log -w, /recall)
	}
	if old != nil && old.dead() {
		e.in.WorldClosed(old.id()) // zombie kept a temporary world for as long as it was in front
	}
	e.emitEvent("", "foreground", "foreground", map[string]any{"session": name})
	if !quiet {
		e.in.FireHookArgs("WORLD", name)
	}
}

// ---- tf.Sessions ----

var _ tf.Client = (*Engine)(nil)

// HasSession implements tf.Sessions.
func (e *Engine) HasSession(world string) bool { return e.sessions[world] != nil }

// SessionOpen implements tf.Sessions.
func (e *Engine) SessionOpen(world string) bool {
	s := e.sessions[world]
	return s != nil && s.open()
}

// IsForeground implements tf.Sessions.
func (e *Engine) IsForeground(world string) bool {
	s := e.sessions[world]
	return s != nil && s == e.fg
}

// ForegroundWorld implements tf.Sessions.
func (e *Engine) ForegroundWorld() string {
	if e.fg == nil {
		return ""
	}
	return e.fg.id()
}

// XWorld implements tf.Sessions.
func (e *Engine) XWorld() string { return e.xworld }

func (e *Engine) pick(world string) *session {
	if world == "" {
		world = e.in.CurrentWorld()
	}
	if world == "" {
		return e.fg
	}
	return e.sessions[world]
}

// Send implements tf.Sessions: TF's sends go through the send boundary (Lua and JS aliases).
func (e *Engine) Send(world, text string) bool {
	ref, ok := e.resolveWorld(world)
	if !ok {
		return false
	}
	if ref.attach != nil {
		return e.attSend(ref.attach, text, true) // a world a relay holds (attached.go)
	}
	s := ref.direct
	if s == nil || !s.open() {
		return false
	}
	sent := false
	e.viaTFPort(s.id(), func() { // TF's sends reach main through its port (contexts.go)
		var ok bool
		if text, ok = e.atSend(s.id(), text); !ok {
			sent = true
			return
		}
		sent = s.sendLine(text) == nil
	})
	return sent
}

// ConnectWorld implements tf.Sessions.
func (e *Engine) ConnectWorld(w tfe.WorldInfo, o tfe.ConnectOptions) error {
	return e.connect(w, o)
}

// FlushPartial implements tf.Sessions.
func (e *Engine) FlushPartial(world string) {
	if s := e.sessions[world]; s != nil {
		s.flushPartial()
	}
}

// Zombie implements tf.Sessions.
func (e *Engine) Zombie(world, reason string) {
	if s := e.sessions[world]; s != nil {
		s.endReason = reason
		e.zombie(s)
	}
}

// SetForeground implements tf.Sessions.
func (e *Engine) SetForeground(world string, quiet bool) {
	if world == "" {
		e.foreground(nil, quiet)
		return
	}
	if s := e.sessions[world]; s != nil {
		e.foreground(s, quiet)
	}
}

// SocketFacts implements tf.Sessions.
func (e *Engine) SocketFacts() []tf.SocketFacts {
	out := make([]tf.SocketFacts, 0, len(e.order))
	for _, s := range e.order {
		out = append(out, tf.SocketFacts{
			World: s.id(), Host: s.world.Host, Port: s.world.Port, Addr: s.addr, State: s.state,
			SSL: s.world.SSL, NoLogin: s.opts.NoLogin, Unseen: s.unread,
			Foreground: s == e.fg, LastRecv: s.lastRecv, LastSend: s.lastSend,
		})
	}
	return append(out, e.attSocketFacts()...)
}

// attSocketFacts lists the worlds relays hold for this window (attached tabs) as sockets, after
// the direct ones: named "<world>@<relay>" (so it never collides with a direct socket and says
// where the connection lives), with Relay set; tf.Host refuses /fg and /dc on them.
func (e *Engine) attSocketFacts() []tf.SocketFacts {
	aws := make([]*attWorld, 0, len(e.att.worlds))
	for _, aw := range e.att.worlds {
		if aw.seen && aw.relay != "" {
			aws = append(aws, aw)
		}
	}
	sort.Slice(aws, func(i, j int) bool { return aws[i].window < aws[j].window })
	out := make([]tf.SocketFacts, 0, len(aws))
	for _, aw := range aws {
		name := aw.info.Name
		if name == "" {
			name = aw.key
		}
		st := tfe.SockConnected
		if !aw.open {
			st = tfe.SockDead
		}
		out = append(out, tf.SocketFacts{
			World: name + "@" + aw.relay, Host: aw.info.Host, Port: strconv.Itoa(aw.info.Port),
			State: st, SSL: aw.info.TLS, Unseen: int(aw.info.Unread), Relay: aw.relay,
		})
	}
	return out
}

// SetPrompt implements tf.Sessions.
func (e *Engine) SetPrompt(world, text string) {
	if s := e.sessions[world]; s != nil && s.prompt != text {
		s.prompt = text
		e.emitEvent(s.id(), "prompt", "prompt", map[string]any{"session": s.id(), "text": text})
	}
}

// RequestEcho implements tf.Sessions.
func (e *Engine) RequestEcho(world string, on bool) {
	if s := e.pick(world); s != nil && s.conn != nil {
		if s.w != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = s.w.Flush(ctx)
			cancel()
		}
		s.conn.RequestEcho(on)
		e.in.SetLocalEcho(s.id(), !s.conn.Enabled(telnet.OptEcho, telnet.Them))
	}
}

// WorldEvent implements tf.Sessions: the window's world list may have changed.

// ---- tf.Terminal: the window is the terminal ----

// Started implements tf.Terminal.
func (e *Engine) Started() time.Time { return e.started }

// TermSize implements tf.Terminal.
func (e *Engine) TermSize() (int, int) { return e.caps.Cols, e.caps.Rows }

// WinLines implements tf.Terminal.
func (e *Engine) WinLines() int { return max(e.caps.Rows-2, 1) }

// Paused implements tf.Terminal: the window scrolls on its own; nothing is held.
func (e *Engine) Paused(string) bool { return false }

// Held implements tf.Terminal.
func (e *Engine) Held(string) int { return 0 }

// ScrollMore implements tf.Terminal.
func (e *Engine) ScrollMore(int) int { return 0 }

// Refilter implements tf.Terminal (/limit): the window refetches the session's output.
// The screen keeps the new filter (a snapshot of tf's, safe off the loop), counts the lines it
// lets through so /limit can say "No lines matched criteria." as tf does, and tells the window to
// fetch the screen again.
func (e *Engine) Refilter(world string) int {
	r := e.console
	if s := e.sessions[world]; s != nil {
		r = s.out
	}
	r.keep = nil
	if f := e.in.LimitFilter(world); f != nil {
		r.keep = func(l gui.Line) bool { return !f(l.Text(), limitAttrs(l.Spans)) }
	}
	n := r.visible()
	e.emitOnce(world, "reset", map[string]any{"session": world})
	return n
}

// limitAttrs is what "/limit -a" looks at: tf keeps a line that has any display attribute, of
// the whole line or of some of its characters (its "interesting" test). A styled span is
// reported as "h", which the core's filter counts as an attribute.
func limitAttrs(spans []gui.Span) string {
	for _, sp := range spans {
		if sp.Fg != nil || sp.Bg != nil || sp.B || sp.Dim || sp.I || sp.U || sp.St || sp.Blink || sp.Rev {
			return "h"
		}
	}
	return ""
}

// Beep implements tf.Terminal.
func (e *Engine) Beep() {
	e.emitOnce(e.ForegroundWorld(), "bell", map[string]any{"session": e.ForegroundWorld()})
}

// Suspend implements tf.Terminal: a window does not suspend.
func (e *Engine) Suspend() bool { return false }

// DoKey implements tf.Terminal.
func (e *Engine) DoKey(op string) {
	if op == "CLEAR" {
		// /clear and /dokey clear: the window shows nothing from before; the lines stay in the history
		fg := e.ForegroundWorld()
		if s := e.sessions[fg]; s != nil {
			s.out.clear()
		} else if fg == "" {
			e.console.clear()
		}
		e.emitOnce(fg, "reset", map[string]any{"session": fg})
	}
}

var _ = head.Entry

// charsetName is a world's encoding as the window shows it ("UTF-8" for the default).
// offlineCharset is the charset a session starts with, and where that came from: the one chosen for
// the connection, else the world's override, else automatic (UTF-8 until something is found out).
func (s *session) offlineCharset() (name, source string) {
	if strings.EqualFold(s.charset, gnet.CharsetAuto) {
		return "UTF-8", telnet.CharsetDefault
	}
	if s.charset != "" {
		if cs, err := gnet.LookupCharset(s.charset); err == nil {
			return cs.Name(), telnet.CharsetChosen
		}
	}
	if !gnet.CharsetIsAuto(s.world.Charset) {
		if cs, err := gnet.LookupCharset(s.world.Charset); err == nil {
			return cs.Name(), telnet.CharsetOverride
		}
		return "ISO-8859-1", telnet.CharsetOverride // a name we do not know is read as Latin-1 (ApplyCharset)
	}
	return "UTF-8", telnet.CharsetDefault
}

// charsetNotice says, once per change, when a game makes the connection use a different charset than
// the world's setting, so a setting that says one thing and a game that says another is not a mystery.
func (e *Engine) charsetNotice(s *session) {
	if s.conn == nil {
		return
	}
	name, src := s.conn.Charset(), s.conn.CharsetSource()
	if key := name + "|" + src; key == s.charNote {
		return
	} else {
		s.charNote = key
	}
	// Only a surprise is worth a line: a world set to one charset whose game did not offer it. A
	// negotiated or detected charset that matches the setting is routine (/charset shows it).
	if src != telnet.CharsetNegotiated || gnet.CharsetIsAuto(s.world.Charset) {
		return
	}
	cs, err := gnet.LookupCharset(s.world.Charset)
	if err == nil && cs.Name() == name {
		return
	}
	msg := "% charset: " + name + ". The world is set to " + s.world.Charset + ", but the game did not offer it."
	e.echoTo(s, "", msg)
}

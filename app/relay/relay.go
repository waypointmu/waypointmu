// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package relay connects a world through a hosted relay (wpmu internal/relay with
// relay_auth=jwt) for an application that is not a browser: the player signs in somewhere else and
// hands over the relay's address and token, and the relay keeps the game connection while the
// application is away.
//
// What it promises:
//
//   - A game the relay was holding is taken up again by its session id, so the relay sends what was
//     missed and no login runs.
//   - A game the relay no longer holds is never dialed again by that attempt: it fails with the
//     reason "timed_out". Only a later attempt, which the caller makes because the player asked,
//     opens a new connection.
//   - Closing the application does not end the game. A disconnect the player asked for does.
//   - Losing the sign-in does not end a game either: the same player takes it up after signing in
//     again. Logging out (SignOut) does.
package relay

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/waypointmu/waypointmu/tfe"

	"github.com/waypointmu/waypointmu/app/engine"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/route"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// Via is the value of a world's connection choice that means the hosted relay.
const Via = "relay"

// Why a relay connection could not be made or ended (engine.SessionInfo.EndReason).
const (
	TimedOut   = "timed_out"  // the relay no longer holds the game
	Elsewhere  = "elsewhere"  // another of the player's devices has it
	SignedOut  = "signed_out" // no account, or the relay refused the token
	NotAllowed = "not_allowed"
	Lost       = "relay_lost" // the relay stopped without keeping the game
	Idle       = "idle"

	ConnectFailed = "connect_failed" // the relay could not reach the game
)

// Protocol is the number sent with the application's version on every dial.
const Protocol = 1

// Close codes of wpmu internal/relay.
const (
	codeTakenOver  = websocket.StatusCode(4001)
	codeSignIn     = websocket.StatusCode(4401)
	codeNotAllowed = websocket.StatusCode(4403)
	codeGone       = websocket.StatusCode(4404)
	codeIdle       = websocket.StatusCode(4408)
	codeElsewhere  = websocket.StatusCode(4409)
	codeLost       = websocket.StatusCode(4410)
)

// Error is a relay failure with its reason.
type Error struct{ Reason, Msg string }

func (e *Error) Error() string { return e.Msg }

// EndReason is what a session ended by this error says.
func (e *Error) EndReason() string { return e.Reason }

var words = map[string]string{
	TimedOut:   "the connection timed out while you were away",
	Elsewhere:  "this game is open on another of your devices",
	SignedOut:  "sign in to connect through the relay",
	NotAllowed: "the relay does not allow this connection",
	Lost:       "the relay stopped and could not keep this game",
	Idle:       "the relay closed this game because nothing was typed for a long time",

	ConnectFailed: "the relay could not connect",
}

func fail(reason, detail string) *Error {
	msg := words[reason]
	if detail != "" {
		msg += " (" + detail + ")"
	}
	return &Error{Reason: reason, Msg: msg}
}

// game is what is remembered of a world's connection on a relay.
type game struct {
	Session string `json:"session,omitempty"`
	URL     string `json:"url"` // the relay that holds it
	Host    string `json:"host"`
	Port    int    `json:"port"`
	// TLS is whether the game was opened with tls=1. The relay gives a game back only to a dial
	// that says the same, whatever the world has learned about its encryption since.
	TLS bool `json:"tls,omitempty"`
	// Take: the next attempt takes the game from the device showing it (the player asked again).
	Take bool `json:"take,omitempty"`
}

type saved struct {
	Device string `json:"device"`
	// Account is whose games these are (the token's "sub"); "" when no token has said.
	Account string           `json:"account,omitempty"`
	Games   map[string]*game `json:"games"`
}

// Options configure a Client.
type Options struct {
	Dir      string // where relay.json is kept
	Version  string // the application's version
	Platform string // ios, android, ...

	// Place, when set, names the relay for each new game, so that a player's games may be on
	// different ones; a game already held goes back to the relay holding it without being asked
	// about. as is what the player calls the world; avoid names relays that could not be reached a
	// moment ago. With it SetAccount needs no address.
	Place func(ctx context.Context, host string, port int, as string, avoid []string) (At, error)
}

// At is a relay: its name and its address.
type At struct{ Name, URL string }

// Client is the application's side of the hosted relay.
type Client struct {
	o Options

	mu       sync.Mutex
	url      string // the relay the account is assigned to ("" = signed out)
	token    string
	state    saved
	live     map[*conn]bool
	stopping bool
}

// New reads what was kept in o.Dir.
func New(o Options) *Client {
	c := &Client{o: o, live: map[*conn]bool{}}
	if b, err := os.ReadFile(c.file()); err == nil {
		_ = json.Unmarshal(b, &c.state)
	}
	if c.state.Games == nil {
		c.state.Games = map[string]*game{}
	}
	if c.state.Device == "" {
		c.state.Device = newDevice()
		c.saveLocked()
	}
	return c
}

// newDevice is this installation's id at relays: a held game is found again by it.
func newDevice() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) file() string { return filepath.Join(c.o.Dir, "relay.json") }

func (c *Client) saveLocked() {
	b, err := json.Marshal(c.state)
	if err != nil {
		return
	}
	tmp := c.file() + ".new"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, c.file())
	}
}

// Address checks a relay address and gives the WebSocket URL to dial. The token goes over it, so
// anything but TLS is refused, except to this machine.
func Address(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("that is not a relay address")
	}
	switch u.Scheme {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", errors.New("a relay is reached over https")
		}
		u.Scheme = "ws"
	default:
		return "", errors.New("that is not a relay address")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/telnet"
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return u.String(), nil
}

// SetAccount signs in, or hands over a refreshed token, which open connections are told.
//
// Both empty means there is no usable sign-in (the session expired or was refused): open
// connections are dropped, ending as signed_out, and the relay keeps the games for when the same
// player signs in again. A token of another account forgets the first one's games. A player who
// logs out goes through SignOut.
func (c *Client) SetAccount(relayURL, token string) error {
	if relayURL == "" && token == "" {
		c.mu.Lock()
		c.url, c.token = "", ""
		live := c.takeLive()
		c.mu.Unlock()
		cut(live)
		return nil
	}
	if token == "" {
		return errors.New("a relay needs a sign-in token")
	}
	u := ""
	if relayURL != "" || c.o.Place == nil {
		var err error
		if u, err = Address(relayURL); err != nil {
			return err
		}
	}
	c.mu.Lock()
	changed := c.token != token
	var gone []*conn
	if who := subject(token); who != "" && who != c.state.Account {
		if c.state.Account != "" {
			gone = c.takeLive()
			c.state.Games = map[string]*game{}
		}
		c.state.Account = who
		c.saveLocked()
	}
	c.url, c.token = u, token
	var live []*conn
	for x := range c.live {
		live = append(live, x)
	}
	c.mu.Unlock()
	cut(gone)
	if changed {
		for _, x := range live {
			go x.auth(token)
		}
	}
	return nil
}

// subject is the account a sign-in token names, "" if it does not say. The relay verifies the
// token; this only tells one player's games from another's.
func subject(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		Sub string `json:"sub"`
	}
	if json.Unmarshal(b, &claims) != nil {
		return ""
	}
	return claims.Sub
}

// takeLive takes the open connections off the client, so that closing them decides nothing about
// the games (mu held).
func (c *Client) takeLive() []*conn {
	var out []*conn
	for x := range c.live {
		out = append(out, x)
	}
	c.live = map[*conn]bool{}
	return out
}

// cut drops connections without ending their games.
func cut(live []*conn) {
	for _, x := range live {
		x.why.Store(fail(SignedOut, ""))
		_ = x.ws.CloseNow()
	}
}

// Place is a game SignOut could not end.
type Place struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// SignOut logs out: it ends the games the relay holds for this installation, or with all every
// game of the account on any device (for deleting the account), and forgets the account. It needs
// the token it was given, so it comes before the sign-in is revoked. left is what is still on a
// relay; with all, err says the relay could not be asked what else there is. The account is
// forgotten whatever happens.
func (c *Client) SignOut(ctx context.Context, all bool) (left []Place, err error) {
	left = []Place{}
	c.mu.Lock()
	base, token := c.url, c.token
	games := c.state.Games
	live := c.takeLive()
	c.url, c.token = "", ""
	c.state.Games, c.state.Account = map[string]*game{}, ""
	c.saveLocked()
	c.mu.Unlock()

	if token == "" {
		cut(live)
		for _, g := range games {
			if g.Session != "" {
				left = append(left, Place{g.Host, g.Port})
			}
		}
		if all {
			err = fail(SignedOut, "")
		}
		return left, err
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	done := map[string]bool{} // session ids dealt with
	open := map[string]bool{} // worlds with a connection now
	for _, x := range live {
		open[x.world] = true
		x.why.Store(fail(SignedOut, ""))
		g := games[x.world]
		if g != nil && g.Session != "" {
			done[g.Session] = true
		}
		wg.Add(1)
		go func() { // the normal status ends the game
			defer wg.Done()
			if x.ws.Close(websocket.StatusNormalClosure, "") != nil && g != nil {
				mu.Lock()
				left = append(left, Place{g.Host, g.Port})
				mu.Unlock()
			}
		}()
	}
	end := func(at, id, host string, port int, useTLS bool) {
		done[id] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !c.end(ctx, at, token, id, host, port, useTLS, all) {
				mu.Lock()
				left = append(left, Place{host, port})
				mu.Unlock()
			}
		}()
	}
	relays := map[string]bool{}
	if base != "" {
		relays[base] = true
	}
	for world, g := range games {
		relays[g.URL] = true
		if g.Session != "" && !open[world] && !done[g.Session] {
			end(g.URL, g.Session, g.Host, g.Port, g.TLS)
		}
	}
	if all {
		for at := range relays {
			list, e := c.games(ctx, at, token)
			if e != nil {
				err = e
				continue
			}
			for _, g := range list {
				if !done[g.ID] {
					end(at, g.ID, g.Host, g.Port, g.TLS)
				}
			}
		}
	}
	wg.Wait()
	return left, err
}

// end takes up a held game only to disconnect it, and says whether this player's part in it is
// over. Without take, a game another device is showing is that device's and is left to it.
func (c *Client) end(ctx context.Context, base, token, id, host string, port int, useTLS, take bool) bool {
	q := url.Values{}
	q.Set("host", host)
	q.Set("port", strconv.Itoa(port))
	if useTLS {
		q.Set("tls", "1")
	}
	c.mu.Lock()
	q.Set("device", c.state.Device)
	c.mu.Unlock()
	q.Set("session", id)
	if !take {
		q.Set("if", "free")
	}
	ws, _, err := c.open(ctx, base, q, token)
	if err != nil {
		var re *Error
		if errors.As(err, &re) {
			return re.Reason == TimedOut || re.Reason == Lost || re.Reason == Idle || re.Reason == Elsewhere && !take
		}
		return false
	}
	return ws.Close(websocket.StatusNormalClosure, "") == nil
}

// SignedIn reports whether an account was handed over.
func (c *Client) SignedIn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token != ""
}

// Holds reports whether a session id is remembered for a world, so that connecting it again can
// only take up that game.
func (c *Client) Holds(world string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.state.Games[world]
	return g != nil && g.Session != ""
}

// Account is whose games are remembered, "" when no token has said.
func (c *Client) Account() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Account
}

// Held is the id of the game remembered for a world, "" when none.
func (c *Client) Held(world string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if g := c.state.Games[world]; g != nil {
		return g.Session
	}
	return ""
}

// Shutdown is called before the application closes its connections: they are dropped, not ended,
// so the relay keeps the games.
func (c *Client) Shutdown() {
	c.mu.Lock()
	c.stopping = true
	c.mu.Unlock()
}

func (c *Client) forget(world string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Games[world] != nil {
		delete(c.state.Games, world)
		c.saveLocked()
	}
}

func (c *Client) dialOptions() *websocket.DialOptions {
	h := http.Header{}
	h.Set("User-Agent", "WaypointMU/"+c.o.Version+" ("+c.o.Platform+")")
	return &websocket.DialOptions{Subprotocols: []string{"telnet.mudstandards.org", "telnet"}, HTTPHeader: h}
}

func (c *Client) query(q url.Values) url.Values {
	q.Set("app", c.o.Platform)
	q.Set("appv", c.o.Version)
	q.Set("proto", strconv.Itoa(Protocol))
	return q
}

type reply struct {
	Type     string     `json:"type"`
	OK       bool       `json:"ok"`
	Joined   bool       `json:"joined"`
	ID       string     `json:"id"`
	Sessions []OpenGame `json:"sessions"`
}

func authMessage(token string) []byte {
	b, _ := json.Marshal(map[string]string{"type": "auth", "token": token})
	return b
}

// refused turns a close or a failed handshake into the reason it stands for.
func refused(err error) *Error {
	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		return nil
	}
	switch ce.Code {
	case codeSignIn:
		return fail(SignedOut, ce.Reason)
	case codeNotAllowed:
		return fail(NotAllowed, ce.Reason)
	case codeGone:
		return fail(TimedOut, "")
	case codeElsewhere, codeTakenOver:
		return fail(Elsewhere, "")
	case codeIdle:
		return fail(Idle, "")
	case codeLost:
		return fail(Lost, "")
	}
	return nil
}

// open dials the relay and signs in.
func (c *Client) open(ctx context.Context, base string, q url.Values, token string) (*websocket.Conn, reply, error) {
	var r reply
	ws, resp, err := websocket.Dial(ctx, base+"?"+c.query(q).Encode(), c.dialOptions())
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusForbidden {
			return nil, r, fail(NotAllowed, "")
		}
		// the dialer's error names the whole URL: the reason is enough
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, r, fmt.Errorf("the relay cannot be reached: %w", err)
	}
	ws.SetReadLimit(32 << 20)
	if err := ws.Write(ctx, websocket.MessageText, authMessage(token)); err != nil {
		_ = ws.CloseNow()
		return nil, r, fmt.Errorf("the relay cannot be reached: %w", err)
	}
	typ, p, err := ws.Read(ctx)
	if err != nil {
		_ = ws.CloseNow()
		if e := refused(err); e != nil {
			return nil, r, e
		}
		return nil, r, fmt.Errorf("the relay did not answer: %w", err)
	}
	if typ != websocket.MessageText || json.Unmarshal(p, &r) != nil || r.Type != "auth" || !r.OK {
		_ = ws.CloseNow()
		return nil, r, errors.New("the relay gave an answer this application does not understand")
	}
	return ws, r, nil
}

// Dial implements engine.Dialer: it connects w through the relay, taking up the game the relay
// holds for it if one is remembered.
func (c *Client) Dial(ctx context.Context, w tfe.WorldInfo, env *telnet.Env, tr *engine.DialTrace) (*gnet.Conn, error) {
	port, err := strconv.Atoi(w.Port)
	if err != nil {
		return nil, &engine.DialError{Addr: w.Host + " " + w.Port, Why: "bad port"}
	}
	if env == nil {
		env = telnet.NewEnv()
	}
	var o gnet.Options
	o.Env = env
	if tr != nil {
		o.Without, o.Tap = tr.Without, tr.Tap
	}
	t := &transport{c: c, world: w.Name, host: w.Host, port: port, tls: w.SSL}
	if tr != nil {
		t.mode, t.kind, t.from = tr.Mode, tr.Kind, tr.From
	}
	conn, err := gnet.Dial(ctx, t, w.Host, w.Port, o)
	if err != nil {
		return nil, err
	}
	if tr != nil {
		if t.resumed && tr.Resumed != nil {
			tr.Resumed()
		}
		if tr.Connected != nil {
			tr.Connected(w.Host + " " + w.Port)
		}
	}
	return conn, nil
}

type transport struct {
	c       *Client
	world   string
	host    string
	port    int
	tls     bool
	mode    string // what the relay is asked to find out ("": nothing)
	kind    func(string)
	from    *gnet.Position // how far the game has been seen
	resumed bool
}

func (*transport) Name() string { return Via }

func (t *transport) Dial(ctx context.Context, _, _ string) (net.Conn, error) {
	c := t.c
	c.mu.Lock()
	base, token, device, account := c.url, c.token, c.state.Device, c.state.Account
	var held *game
	if g := c.state.Games[t.world]; g != nil && g.Host == t.host && g.Port == t.port {
		x := *g
		held = &x
	}
	c.mu.Unlock()
	if token == "" {
		return nil, fail(SignedOut, "")
	}

	q := url.Values{}
	q.Set("host", t.host)
	q.Set("port", strconv.Itoa(t.port))
	resume := held != nil && held.Session != ""
	asTLS := t.mode == "" && t.tls
	switch {
	case resume:
		if asTLS = held.TLS; asTLS {
			q.Set("tls", "1")
		}
	case t.mode != "":
		// say=1: the relay's first line says what it connected, which is kept for next time
		q.Set("tls", t.mode)
		q.Set("say", "1")
	case t.tls:
		q.Set("tls", "1")
	}
	q.Set("device", device)
	q.Set("announce", "1")
	q.Set("as", t.world)
	q.Set("resume", "1")
	if resume {
		base = held.URL // the game is on the relay that was holding it
		q.Set("session", held.Session)
		if p := t.from; p != nil && p.Session == held.Session {
			q.Set("from", strconv.FormatInt(p.Off, 10))
			q.Set("oob", strconv.FormatInt(p.OOB, 10))
		}
		if !held.Take {
			q.Set("if", "free")
		}
	} else {
		q.Set("join", "1")
	}

	var ws *websocket.Conn
	var r reply
	var err error
	if resume || c.o.Place == nil {
		ws, r, err = c.open(ctx, base, q, token)
	} else {
		ws, r, base, err = c.openPlaced(ctx, q, token, t)
	}
	if err != nil {
		var re *Error
		if resume && errors.As(err, &re) {
			switch re.Reason {
			case TimedOut, Lost:
				c.forget(t.world)
			case Elsewhere:
				c.take(t.world)
			}
		}
		return nil, err
	}
	t.resumed = resume || r.Joined

	x := &conn{c: c, ws: ws, world: t.world, kind: t.kind, say: t.mode != "" && !t.resumed, fresh: !t.resumed}
	c.mu.Lock()
	if c.token == "" || c.state.Account != account {
		// logged out, or another player, while this was dialing
		c.mu.Unlock()
		if t.resumed {
			_ = ws.CloseNow()
		} else {
			_ = ws.Close(websocket.StatusNormalClosure, "")
		}
		return nil, fail(SignedOut, "")
	}
	if c.token != token {
		go x.auth(c.token)
	}
	g := &game{URL: base, Host: t.host, Port: t.port, TLS: asTLS}
	if resume {
		g.Session = held.Session
		x.m.session = held.Session
	}
	c.state.Games[t.world] = g
	c.live[x] = true
	c.saveLocked()
	c.mu.Unlock()
	return x, nil
}

// placedWait is how long the first relay given for a new game may take to answer.
const placedWait = 12 * time.Second

// openPlaced dials the relay the player is given for a new game, and once more elsewhere when that
// one cannot be reached. What a relay itself answers is final.
func (c *Client) openPlaced(ctx context.Context, q url.Values, token string, t *transport) (ws *websocket.Conn, r reply, base string, err error) {
	var avoid []string
	for try := range 2 {
		at, perr := c.o.Place(ctx, t.host, t.port, t.world, avoid)
		if perr != nil {
			if err == nil {
				err = perr
			}
			return nil, r, "", err
		}
		if base, perr = Address(at.URL); perr != nil {
			return nil, r, "", perr
		}
		one, cancel := ctx, context.CancelFunc(func() {})
		if try == 0 {
			one, cancel = context.WithTimeout(ctx, placedWait) // leaves time for the other one
		}
		ws, r, err = c.open(one, base, q, token)
		cancel()
		if err == nil {
			return ws, r, base, nil
		}
		var re *Error
		if errors.As(err, &re) || ctx.Err() != nil {
			return nil, r, "", err
		}
		avoid = append(avoid, at.Name)
	}
	return nil, r, "", err
}

func (c *Client) take(world string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if g := c.state.Games[world]; g != nil {
		g.Take = true
		c.saveLocked()
	}
}

func (c *Client) announced(world, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if g := c.state.Games[world]; g != nil && g.Session != id {
		g.Session = id
		c.saveLocked()
	}
}

// conn is one game over the relay: binary frames are the telnet stream, text frames are the
// relay's own.
type conn struct {
	c     *Client
	ws    *websocket.Conn
	world string

	// read side only
	m     marks
	rest  []byte
	kind  func(string)
	say   bool // the first bytes may be the relay saying what it connected
	fresh bool // a dial of ours: the game may still turn out not to be reachable
	heard bool

	why atomic.Pointer[Error] // why this application dropped it, when it did

	mu       sync.Mutex
	deadline time.Time
}

// Read gives the game's bytes, and never replayed and live ones at once (Mark says which).
func (x *conn) Read(p []byte) (int, error) {
	for len(x.rest) == 0 {
		typ, b, err := x.ws.Read(context.Background())
		if err != nil {
			return 0, x.ended(err)
		}
		if typ == websocket.MessageBinary {
			x.rest = x.first(b)
			continue
		}
		var r reply
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		switch {
		case r.Type == "session" && r.ID != "":
			x.m.session = r.ID
			x.c.announced(x.world, r.ID)
		case r.Type == "replay":
			var f replayMark
			if json.Unmarshal(b, &f) == nil && x.m.begin(f) {
				return 0, nil // something to say before more bytes come
			}
		}
	}
	n := len(x.rest)
	if x.m.left > 0 {
		n = min(n, x.m.left)
	}
	n = copy(p, x.rest[:n])
	x.rest = x.rest[n:]
	x.m.take(p[:n])
	return n, nil
}

// first notes that the game is there, and takes the relay's line about the kind of connection off
// the stream (the engine says it itself).
func (x *conn) first(b []byte) []byte {
	if x.heard || len(b) == 0 {
		return b
	}
	x.heard = true
	said := ""
	if x.say {
		for _, k := range []string{route.KindTLS, route.KindWSS, route.KindPlain, route.KindWS} {
			if rest, ok := bytes.CutPrefix(b, []byte(route.Line(k)+"\r\n")); ok {
				x.m.tally.feed(b[:len(b)-len(rest)]) // the relay counted its own line
				b, said = rest, k
				break
			}
		}
	}
	if x.kind != nil {
		x.kind(said)
	}
	return b
}

// ended sorts out why reading stopped, and what of the game is still to be had.
func (x *conn) ended(err error) error {
	x.drop()
	if why := x.why.Load(); why != nil {
		return why
	}
	if e := refused(err); e != nil {
		switch e.Reason {
		case TimedOut, Lost, Idle:
			x.c.forget(x.world)
		case Elsewhere:
			x.c.take(x.world)
		}
		return e
	}
	var ce websocket.CloseError
	if x.fresh && !x.heard && errors.As(err, &ce) && ce.Code == websocket.StatusTryAgainLater {
		x.c.forget(x.world) // the relay could not reach the game, so it holds nothing
		return fail(ConnectFailed, ce.Reason)
	}
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure, websocket.StatusGoingAway: // the game ended
		x.c.forget(x.world)
		return io.EOF
	}
	return err // the network: the relay keeps the game
}

func (x *conn) drop() {
	x.c.mu.Lock()
	delete(x.c.live, x)
	x.c.mu.Unlock()
}

func (x *conn) send(typ websocket.MessageType, p []byte) error {
	x.mu.Lock()
	d := x.deadline
	x.mu.Unlock()
	if d.IsZero() {
		d = time.Now().Add(30 * time.Second)
	}
	ctx, cancel := context.WithDeadline(context.Background(), d)
	defer cancel()
	return x.ws.Write(ctx, typ, p)
}

func (x *conn) Write(p []byte) (int, error) {
	if err := x.send(websocket.MessageBinary, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (x *conn) auth(token string) { _ = x.send(websocket.MessageText, authMessage(token)) }

// Close is the player disconnecting, unless the application is closing: the normal status tells
// the relay to end the game, and dropping the socket tells it to keep it.
func (x *conn) Close() error {
	x.c.mu.Lock()
	stopping, open := x.c.stopping, x.c.live[x]
	delete(x.c.live, x)
	x.c.mu.Unlock()
	if stopping || !open {
		return x.ws.CloseNow()
	}
	x.c.forget(x.world)
	go func() { _ = x.ws.Close(websocket.StatusNormalClosure, "") }() // waits for the relay's answer
	return nil
}

type addr struct{}

func (addr) Network() string { return "websocket" }
func (addr) String() string  { return Via }

func (x *conn) LocalAddr() net.Addr             { return addr{} }
func (x *conn) RemoteAddr() net.Addr            { return addr{} }
func (x *conn) SetDeadline(t time.Time) error   { return x.SetWriteDeadline(t) }
func (x *conn) SetReadDeadline(time.Time) error { return errors.New("relay: no read deadline") }
func (x *conn) SetWriteDeadline(t time.Time) error {
	x.mu.Lock()
	x.deadline = t
	x.mu.Unlock()
	return nil
}

// OpenGame is a game the relay holds for the signed-in player, on any device.
type OpenGame struct {
	ID    string    `json:"id"`
	Host  string    `json:"host"`
	Port  int       `json:"port"`
	TLS   bool      `json:"tls"`
	Since time.Time `json:"since"`
}

// Games asks the account's relay which games it holds.
func (c *Client) Games(ctx context.Context) ([]OpenGame, error) {
	c.mu.Lock()
	base, token := c.url, c.token
	c.mu.Unlock()
	if token == "" {
		return nil, fail(SignedOut, "")
	}
	return c.games(ctx, base, token)
}

func (c *Client) games(ctx context.Context, base, token string) ([]OpenGame, error) {
	q := url.Values{}
	q.Set("sessions", "1")
	ws, _, err := c.open(ctx, base, q, token)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ws.CloseNow() }()
	for {
		typ, p, err := ws.Read(ctx)
		if err != nil {
			return nil, fmt.Errorf("the relay did not list its games: %w", err)
		}
		var r reply
		if typ == websocket.MessageText && json.Unmarshal(p, &r) == nil && r.Type == "sessions" {
			if r.Sessions == nil {
				r.Sessions = []OpenGame{}
			}
			return r.Sessions, nil
		}
	}
}

// Whether a world's game is still there to take up.
const (
	Held    = "held"    // the relay has it
	Gone    = "gone"    // it has not, or there is nothing to take up
	Unknown = "unknown" // the relay cannot say now; taking it up is still safe
)

// Check asks the relay holding a world's game whether it still does.
func (c *Client) Check(ctx context.Context, world string) string {
	c.mu.Lock()
	token := c.token
	var id, base string
	if g := c.state.Games[world]; g != nil {
		id, base = g.Session, g.URL
	}
	c.mu.Unlock()
	if id == "" {
		return Gone
	}
	if token == "" {
		return Unknown
	}
	games, err := c.games(ctx, base, token)
	if err != nil {
		return Unknown
	}
	for _, g := range games {
		if g.ID == id {
			return Held
		}
	}
	c.forget(world) // the next connection the player asks for is a new one
	return Gone
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

// fakeRelay speaks what wpmu internal/relay speaks to a signed-in player: auth, the session id,
// taking a game up by id with what was missed, the list, and the close codes.
type fakeRelay struct {
	mu     sync.Mutex
	games  map[string]*fakeGame
	dials  []string // the query of every game dial
	agents []string
	typed  []string
	closes []websocket.StatusCode // how each game socket ended (-1: dropped)
	next   int
	badTLS bool // the game no longer speaks TLS
}

type fakeGame struct {
	missed string
	tls    bool // asked for with tls=1: the real relay gives a game back only to the same
	ws     *websocket.Conn
}

func (f *fakeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"telnet"}})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx := context.Background()
	say := func(s string) { _ = ws.Write(ctx, websocket.MessageText, []byte(s)) }
	_, p, err := ws.Read(ctx)
	if err != nil {
		return
	}
	if !strings.Contains(string(p), `"token":"good"`) && !strings.Contains(string(p), `.good"`) {
		_ = ws.Close(4401, "that token is not valid")
		return
	}
	q := r.URL.Query()
	f.mu.Lock()
	if q.Get("sessions") == "1" {
		var list []map[string]any
		for id := range f.games {
			list = append(list, map[string]any{"id": id, "host": "game.example", "port": 4000})
		}
		f.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"type": "sessions", "sessions": list})
		say(`{"type":"auth","ok":true}`)
		_ = ws.Write(ctx, websocket.MessageText, b)
		return
	}
	f.dials = append(f.dials, r.URL.RawQuery)
	f.agents = append(f.agents, r.UserAgent())
	if f.badTLS && q.Get("session") == "" && q.Get("tls") == "1" {
		f.mu.Unlock()
		say(`{"type":"auth","ok":true}`)
		_ = ws.Close(websocket.StatusTryAgainLater, "tls: first record does not look like a TLS handshake")
		return
	}
	id := q.Get("session")
	g := f.games[id]
	banner := ""
	switch {
	case id != "" && (g == nil || g.tls != (q.Get("tls") == "1")):
		f.mu.Unlock()
		say(`{"type":"auth","ok":true}`)
		_ = ws.Close(4404, "that game connection has ended")
		return
	case g != nil:
		banner, g.missed = g.missed, ""
	default:
		f.next++
		id = "s" + string(rune('0'+f.next))
		g = &fakeGame{tls: q.Get("tls") == "1"}
		f.games[id] = g
		banner = "Welcome to the game.\r\n"
		if q.Get("say") == "1" {
			banner = "% Connection: TLS (encrypted).\r\n" + banner
		}
	}
	g.ws = ws
	f.mu.Unlock()
	say(`{"type":"auth","ok":true}`)
	say(`{"type":"session","id":"` + id + `"}`)
	_ = ws.Write(ctx, websocket.MessageBinary, []byte(banner))
	for {
		typ, p, err := ws.Read(ctx)
		f.mu.Lock()
		if err != nil {
			f.closes = append(f.closes, websocket.CloseStatus(err))
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure {
				delete(f.games, id)
			}
			f.mu.Unlock()
			return
		}
		if typ == websocket.MessageBinary {
			f.typed = append(f.typed, string(p))
		}
		f.mu.Unlock()
	}
}

// drop is the network going away: the relay keeps the game, which says something meanwhile.
func (f *fakeRelay) drop(missed string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, g := range f.games {
		g.missed = missed
		if g.ws != nil {
			_ = g.ws.CloseNow()
			g.ws = nil
		}
	}
}

func (f *fakeRelay) expire() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, g := range f.games {
		if g.ws != nil {
			_ = g.ws.CloseNow()
		}
		delete(f.games, id)
	}
}

func (f *fakeRelay) logins() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Count(strings.Join(f.typed, ""), "connect Bob hunter2")
}

func (f *fakeRelay) last() (string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.dials) == 0 {
		return "", 0
	}
	return f.dials[len(f.dials)-1], len(f.dials)
}

type relaySession struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Via       string `json:"via"`
	EndReason string `json:"endReason"`
}

func sessionOf(t *testing.T, b *Bridge, id string) relaySession {
	t.Helper()
	var list []relaySession
	if err := json.Unmarshal(call(t, b, "listSessions", nil), &list); err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	return relaySession{}
}

func holds(t *testing.T, b *Bridge, id string) relayHold {
	t.Helper()
	var h relayHold
	if err := json.Unmarshal(call(t, b, "relayHold", map[string]any{"session": id}), &h); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestARelayHoldsTheGameWhileThePhoneIsAway(t *testing.T) {
	f := &fakeRelay{games: map[string]*fakeGame{}}
	srv := httptest.NewServer(f)
	defer srv.Close()

	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	data := t.TempDir()
	h := &heard{}
	k := &keychain{m: map[string]string{}}
	b, err := Start(data, "1.2.3", k, h)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { b.Close() }()

	var w struct {
		ID string `json:"id"`
	}
	// game.example does not resolve: only the relay can reach it
	world := map[string]any{"name": "Lantern", "host": "game.example", "port": 4000, "via": "relay",
		"login": map[string]any{"charName": "Bob"}}
	if err := json.Unmarshal(call(t, b, "saveWorld", world), &w); err != nil || w.ID == "" {
		t.Fatalf("saveWorld: %v", err)
	}
	call(t, b, "setWorldPassword", map[string]any{"id": w.ID, "password": "hunter2"})
	connect := func() relaySession {
		var s relaySession
		if err := json.Unmarshal(call(t, b, "connect", map[string]any{"worldId": w.ID}), &s); err != nil || s.ID == "" {
			t.Fatalf("connect: %v", err)
		}
		return s
	}
	ended := func(id, reason string) {
		eventually(t, "the session to end as "+reason, func() bool {
			s := sessionOf(t, b, id)
			return s.State == "ended" && (reason == "" || s.EndReason == reason)
		})
	}

	// not signed in: it says so, and does not dial the game itself
	s := connect()
	ended(s.ID, "signed_out")

	if got := b.Call("setRelayAccount", `{"url":"http://relay.example","token":"good"}`); !strings.Contains(got, "https") {
		t.Fatalf("a token would cross the network in the clear: %s", got)
	}
	call(t, b, "setRelayAccount", map[string]any{"url": srv.URL, "token": "good"})
	s = connect()
	eventually(t, "the game through the relay", func() bool { return h.has("lines", "Welcome to the game.") })
	eventually(t, "the login", func() bool { return f.logins() == 1 })
	q, _ := f.last()
	for _, part := range []string{"host=game.example", "port=4000", "join=1", "announce=1", "appv=1.2.3", "proto=1", "as=Lantern"} {
		if !strings.Contains(q, part) {
			t.Errorf("the dial does not say %s: %s", part, q)
		}
	}
	if !strings.Contains(f.agents[0], "WaypointMU/1.2.3") {
		t.Errorf("user agent %q", f.agents[0])
	}
	if got := sessionOf(t, b, s.ID); got.Via != "relay" {
		t.Errorf("via = %q", got.Via)
	}

	// the network goes: the relay has the game, and taking it up brings what was missed
	f.drop("A raven taps at the window.\r\n")
	ended(s.ID, "")
	if got := holds(t, b, s.ID); got.Hold != "held" {
		t.Fatalf("hold = %+v", got)
	}
	call(t, b, "reconnect", map[string]any{"session": s.ID})
	eventually(t, "the missed line", func() bool { return h.has("lines", "A raven taps") })
	if q, _ = f.last(); !strings.Contains(q, "session=s1") || !strings.Contains(q, "if=free") || strings.Contains(q, "join=1") {
		t.Errorf("the game was not taken up by its id: %s", q)
	}

	// closing the application keeps the game, and the next run takes it up
	b.Close()
	eventually(t, "the socket to drop", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.closes) >= 1 && len(f.games) == 1
	})
	if f.logins() != 1 {
		t.Fatalf("a game taken up was logged in again: %d", f.logins())
	}
	h = &heard{}
	if b, err = Start(data, "1.2.3", k, h); err != nil {
		t.Fatal(err)
	}
	call(t, b, "setRelayAccount", map[string]any{"url": srv.URL, "token": "good"})
	s = connect()
	eventually(t, "the game taken up", func() bool { q, n := f.last(); return n == 3 && strings.Contains(q, "session=s1") })

	// the hold runs out: it is said, and nothing new is dialed until the player asks
	eventually(t, "connected", func() bool { return sessionOf(t, b, s.ID).State == "connected" })
	f.expire()
	ended(s.ID, "")
	if got := holds(t, b, s.ID); got.Hold != "gone" || got.Reason != "timed_out" {
		t.Fatalf("hold = %+v", got)
	}
	if _, n := f.last(); n != 3 {
		t.Fatalf("asking about the hold dialed a game: %d", n)
	}
	call(t, b, "reconnect", map[string]any{"session": s.ID}) // the player
	eventually(t, "a new game and its login", func() bool { return f.logins() == 2 })

	// a disconnect the player asked for ends the game at the relay
	eventually(t, "connected", func() bool { return sessionOf(t, b, s.ID).State == "connected" })
	call(t, b, "disconnect", map[string]any{"session": s.ID})
	eventually(t, "the game ended at the relay", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.games) == 0 && f.closes[len(f.closes)-1] == websocket.StatusNormalClosure
	})
}

// A resume the relay refuses ends as timed out, never as a new game.
func TestAResumeThatIsTooLateDialsNothing(t *testing.T) {
	f := &fakeRelay{games: map[string]*fakeGame{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	h := &heard{}
	b, err := Start(t.TempDir(), "test", &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	call(t, b, "setRelayAccount", map[string]any{"url": srv.URL, "token": "good"})
	var s relaySession
	if err := json.Unmarshal(call(t, b, "connect", map[string]any{"host": "game.example", "port": 4000, "name": "Quick", "via": "relay"}), &s); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the game", func() bool { return h.has("lines", "Welcome") })
	f.expire()
	eventually(t, "the end", func() bool { return sessionOf(t, b, s.ID).State == "ended" })
	call(t, b, "reconnect", map[string]any{"session": s.ID}) // the page, on its own
	eventually(t, "timed out", func() bool { return sessionOf(t, b, s.ID).EndReason == "timed_out" })
	if len(f.games) != 0 {
		t.Fatalf("a new game was opened: %d", len(f.games))
	}
	if got := holds(t, b, s.ID); got.Hold != "gone" {
		t.Fatalf("hold = %+v", got)
	}
}

// Through a relay an automatic world is found out there, the answer is kept, and a world that had
// TLS asks before it goes without.
func TestAutomaticTLSThroughARelay(t *testing.T) {
	f := &fakeRelay{games: map[string]*fakeGame{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	h := &heard{}
	b, err := Start(t.TempDir(), "test", &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	call(t, b, "setRelayAccount", map[string]any{"url": srv.URL, "token": "good"})
	var w struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(call(t, b, "saveWorld", map[string]any{"name": "Inn", "host": "game.example", "port": 4000, "via": "relay"}), &w)
	connect := func() string {
		return open(t, b, map[string]any{"worldId": w.ID})
	}
	saved := func() string { return string(call(t, b, "listWorlds", nil)) }
	id := connect()
	eventually(t, "the kind kept", func() bool { return strings.Contains(saved(), `"lastEndpoint":"tls"`) })
	if q, _ := f.last(); !strings.Contains(q, "tls=auto") || !strings.Contains(q, "say=1") {
		t.Errorf("first dial: %s", q)
	}
	// found encrypted by asking for "auto": the game is still taken up as it was asked for
	f.drop("The fire crackles.\r\n")
	eventually(t, "the drop", func() bool { return sessionOf(t, b, id).State == "ended" })
	call(t, b, "reconnect", map[string]any{"session": id})
	eventually(t, "the missed line", func() bool { return h.has("lines", "The fire crackles.") })
	eventually(t, "connected again", func() bool { return sessionOf(t, b, id).State == "connected" })
	if got := saved(); !strings.Contains(got, `"tls":true`) || !strings.Contains(got, `"encryptedSeen":true`) {
		t.Errorf("saved: %s", got)
	}
	call(t, b, "disconnect", map[string]any{"session": id})
	eventually(t, "the game ended", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.games) == 0 })

	f.mu.Lock()
	f.badTLS = true
	f.mu.Unlock()
	id = connect()
	eventually(t, "the question", func() bool { return sessionOf(t, b, id).EndReason == "needs_plain_ok" })
	if q, _ := f.last(); !strings.Contains(q, "tls=1") {
		t.Errorf("a world that had TLS was asked for as: %s", q)
	}
	call(t, b, "allowPlain", map[string]any{"session": id, "answer": "always"})
	eventually(t, "the plain connection", func() bool { return sessionOf(t, b, id).State == "connected" })
	if q, _ := f.last(); strings.Contains(q, "tls=") {
		t.Errorf("allowed plain: %s", q)
	}
	eventually(t, "the choice saved", func() bool { return strings.Contains(saved(), `"connect":"plain"`) })
}

func account(who string) string {
	return "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"`+who+`"}`)) + ".good"
}

type signedOut struct {
	Left     []map[string]any `json:"left"`
	Complete bool             `json:"complete"`
}

func TestSigningOutOfTheRelay(t *testing.T) {
	f := &fakeRelay{games: map[string]*fakeGame{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	h := &heard{}
	b, err := Start(t.TempDir(), "test", &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	signIn := func(who string) {
		call(t, b, "setRelayAccount", map[string]any{"url": srv.URL, "token": account(who)})
	}
	connect := func(name string) string {
		id := open(t, b, map[string]any{"host": "game.example", "port": 4000, "name": name, "via": "relay"})
		eventually(t, "connected", func() bool { return sessionOf(t, b, id).State == "connected" })
		return id
	}
	games := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.games) }
	held := func(n int) { eventually(t, "the games at the relay", func() bool { return games() == n }) }
	signOut := func(all bool) signedOut {
		var r signedOut
		if err := json.Unmarshal(call(t, b, "relaySignOut", map[string]any{"all": all}), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	// otherDevice is a game this installation knows nothing of
	otherDevice := func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.games["elsewhere"] = &fakeGame{}
	}

	// the sign-in runs out: the connection goes, the game does not, and the same player takes it up
	signIn("alice")
	id := connect("One")
	held(1)
	call(t, b, "setRelayAccount", map[string]any{"url": "", "token": ""})
	eventually(t, "signed out", func() bool { return sessionOf(t, b, id).EndReason == "signed_out" })
	held(1)
	signIn("alice")
	call(t, b, "reconnect", map[string]any{"session": id})
	eventually(t, "taken up", func() bool { q, _ := f.last(); return strings.Contains(q, "session=s1") })
	eventually(t, "connected", func() bool { return sessionOf(t, b, id).State == "connected" })

	// logging out ends the game in use and the one whose connection was lost, not another device's
	two := connect("Two")
	f.mu.Lock()
	_ = f.games["s2"].ws.CloseNow()
	f.mu.Unlock()
	eventually(t, "the second to drop", func() bool { return sessionOf(t, b, two).State == "ended" })
	otherDevice()
	if r := signOut(false); !r.Complete || len(r.Left) != 0 {
		t.Fatalf("sign out: %+v", r)
	}
	held(1)
	eventually(t, "signed out", func() bool { return sessionOf(t, b, id).EndReason == "signed_out" })
	if got := holds(t, b, two); got.Hold != "gone" {
		t.Errorf("hold after signing out = %+v", got)
	}

	// deleting the account ends every game
	signIn("alice")
	connect("Three")
	held(2)
	if r := signOut(true); !r.Complete {
		t.Fatalf("sign out of all: %+v", r)
	}
	held(0)

	// another player on the same phone does not get the first one's games
	signIn("alice")
	id = connect("Four")
	held(1)
	signIn("bob")
	eventually(t, "the first player's connection to go", func() bool { return sessionOf(t, b, id).State == "ended" })
	_, before := f.last()
	call(t, b, "reconnect", map[string]any{"session": id})
	eventually(t, "a dial", func() bool { _, n := f.last(); return n == before+1 })
	if q, _ := f.last(); strings.Contains(q, "session=") {
		t.Errorf("another player's game was asked for: %s", q)
	}

	// a relay that cannot be reached: it is said what was left
	eventually(t, "connected", func() bool { return sessionOf(t, b, id).State == "connected" })
	f.mu.Lock()
	for _, g := range f.games {
		if g.ws != nil {
			_ = g.ws.CloseNow()
		}
	}
	f.mu.Unlock()
	eventually(t, "the drop", func() bool { return sessionOf(t, b, id).State == "ended" })
	srv.Close()
	if r := signOut(true); r.Complete || len(r.Left) != 1 {
		t.Fatalf("sign out without the relay: %+v", r)
	}
}

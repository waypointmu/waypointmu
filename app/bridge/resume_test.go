// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

// resumeRelay is one held game spoken as wpmu internal/relay speaks to a client that asks to
// resume: the text the game has said, and a replay from the position asked for.
type resumeRelay struct {
	mu    sync.Mutex
	text  string // everything the game has said
	given int    // how much the last connection was given
	ws    *websocket.Conn
	dials []string
	gap   bool
}

func (f *resumeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"telnet"}})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx := context.Background()
	say := func(s string) { _ = ws.Write(ctx, websocket.MessageText, []byte(s)) }
	if _, _, err := ws.Read(ctx); err != nil {
		return
	}
	say(`{"type":"auth","ok":true}`)
	say(`{"type":"session","id":"s1"}`)
	f.mu.Lock()
	f.dials = append(f.dials, r.URL.RawQuery)
	from := f.given
	if v := r.URL.Query().Get("from"); v != "" {
		from, _ = strconv.Atoi(v)
	}
	old := f.text[from:]
	say(fmt.Sprintf(`{"type":"replay","kind":"history","bytes":%d,"from":%d,"to":%d,"oob":0,"gap":%t}`,
		len(old), from, len(f.text), f.gap))
	if old != "" {
		_ = ws.Write(ctx, websocket.MessageBinary, []byte(old))
	}
	f.ws, f.given = ws, len(f.text)
	f.mu.Unlock()
	for {
		if _, _, err := ws.Read(ctx); err != nil {
			return
		}
	}
}

func (f *resumeRelay) game(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text += s
	if f.ws != nil {
		f.given = len(f.text)
		_ = f.ws.Write(context.Background(), websocket.MessageBinary, []byte(s))
	}
}

func (f *resumeRelay) away() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ws = nil
}

func TestAKilledAppResumesFromWhereItWas(t *testing.T) {
	f := &resumeRelay{text: "Welcome to the game.\r\n"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	data := t.TempDir()
	k := &keychain{m: map[string]string{}}
	run := func() (*Bridge, *heard, string) {
		h := &heard{}
		b, err := Start(data, "test", k, h)
		if err != nil {
			t.Fatal(err)
		}
		call(t, b, "setRelayAccount", map[string]any{"url": srv.URL, "token": "good"})
		var s relaySession
		if err := json.Unmarshal(call(t, b, "connect", map[string]any{"host": "game.example", "port": 4000, "name": "Inn", "via": "relay"}), &s); err != nil {
			t.Fatal(err)
		}
		return b, h, s.ID
	}
	b, h, id := run()
	eventually(t, "the greeting", func() bool { return h.has("lines", "Welcome to the game.") })
	call(t, b, "input", map[string]any{"session": id, "text": "whisper a secret"})
	call(t, b, "input", map[string]any{"session": id, "text": "/echo my secret, repeated by a command"}) // the client's own lines
	eventually(t, "the echo", func() bool { return h.has("lines", "repeated by a command") })
	f.game("A fire crackles.\r\n")
	eventually(t, "a live line", func() bool { return h.has("lines", "A fire crackles.") })
	f.away()
	b.Close() // writes what is kept
	kept, _ := filepath.Glob(filepath.Join(data, "relayback", "*.json"))
	if len(kept) != 1 {
		t.Fatalf("kept %v", kept)
	}
	if raw, _ := os.ReadFile(kept[0]); strings.Contains(string(raw), "secret") {
		t.Fatalf("what was typed was written down: %s", raw)
	}

	f.game("A raven taps at the window.\r\n") // while the app is gone
	f.gap = true
	b, h, id = run()
	defer b.Close()
	eventually(t, "the missed line", func() bool { return h.has("lines", "A raven taps") })
	eventually(t, "the gap", func() bool { return h.has("lines", "no longer available") })
	f.mu.Lock()
	q := f.dials[len(f.dials)-1]
	f.mu.Unlock()
	if want := fmt.Sprintf("from=%d", len("Welcome to the game.\r\nA fire crackles.\r\n")); !strings.Contains(q, want) || !strings.Contains(q, "resume=1") {
		t.Fatalf("asked %s, want %s", q, want)
	}
	back := string(call(t, b, "scrollback", map[string]any{"session": id, "limit": 100}))
	for _, part := range []string{"Welcome to the game.", "A fire crackles.", "A raven taps"} {
		if strings.Count(back, part) != 1 {
			t.Errorf("%q is not there once: %s", part, back)
		}
	}
	call(t, b, "relaySignOut", map[string]any{})
	if _, err := os.Stat(filepath.Join(data, "relayback")); !os.IsNotExist(err) {
		t.Errorf("the lines outlived the sign-out: %v", err)
	}
}

// A deleted world leaves nothing of its game on the phone, also while it is connected.
func TestADeletedWorldsLinesAreRemoved(t *testing.T) {
	f := &resumeRelay{text: "Welcome to the game.\r\n"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	data := t.TempDir()
	h := &heard{}
	b, err := Start(data, "test", &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	call(t, b, "setRelayAccount", map[string]any{"url": srv.URL, "token": "good"})
	var w struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(call(t, b, "saveWorld", map[string]any{"name": "Inn", "host": "game.example", "port": 4000, "via": "relay"}), &w)
	open(t, b, map[string]any{"worldId": w.ID})
	eventually(t, "the greeting", func() bool { return h.has("lines", "Welcome") })
	kept := func() int {
		m, _ := filepath.Glob(filepath.Join(data, "relayback", "*.json"))
		return len(m)
	}
	eventually(t, "the kept file", func() bool { return kept() == 1 })
	call(t, b, "deleteWorld", map[string]any{"id": w.ID})
	if kept() != 0 {
		t.Fatal("the deleted world's lines are still there")
	}
	f.game("More from the game.\r\n")
	eventually(t, "the line", func() bool { return h.has("lines", "More from") })
	b.Close()
	if kept() != 0 {
		t.Fatal("they were written again")
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Plays a real game through the bridge, as a phone app would. Skipped unless a game is named:
//
//	WPMU_LIVE_GAME=localhost:24455 WPMU_LIVE_CHAR=TestAlpha WPMU_LIVE_PASS=... go test -run TestLiveGame -v ./app/bridge/
//
// The password is read from the environment and never logged.
func TestLiveGame(t *testing.T) {
	game := os.Getenv("WPMU_LIVE_GAME")
	if game == "" {
		t.Skip("WPMU_LIVE_GAME is not set")
	}
	host, portText, _ := strings.Cut(game, ":")
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("WPMU_LIVE_GAME is host:port, not %q", game)
	}
	char, pass := os.Getenv("WPMU_LIVE_CHAR"), os.Getenv("WPMU_LIVE_PASS")

	t.Setenv("WPMU_HOME", t.TempDir())
	h := &heard{}
	b, err := Start(t.TempDir(), "live", &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	var s struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(call(t, b, "connect", map[string]any{"host": host, "port": port}), &s); err != nil || s.ID == "" {
		t.Fatalf("connect: %q %v", s.ID, err)
	}
	eventually(t, "the game's welcome", func() bool { return h.has("lines", "Login Commands") })
	if char != "" {
		call(t, b, "input", map[string]any{"session": s.ID, "text": "connect " + char + " " + pass})
		eventually(t, "a room after the login", func() bool { return h.has("lines", "Last connect was from") })
	}
	call(t, b, "inputTyped", map[string]any{"session": s.ID, "text": "think bridge says [add(20,22)]"})
	eventually(t, "the game's arithmetic", func() bool { return h.has("lines", "bridge says 42") })
	call(t, b, "inputTyped", map[string]any{"session": s.ID, "text": "look"})
	eventually(t, "the room", func() bool { return h.has("lines", "Bridge") })

	back := string(call(t, b, "scrollback", map[string]any{"session": s.ID, "limit": 500}))
	if !strings.Contains(back, "bridge says 42") {
		t.Fatalf("scrollback is missing what was said: %.200s", back)
	}
	if pass != "" && strings.Contains(back, pass) {
		t.Fatal("the password is in the scrollback")
	}
	if !h.has("session", `"state":"connected"`) {
		t.Fatal("no session event said connected")
	}
	call(t, b, "disconnect", map[string]any{"session": s.ID})
}

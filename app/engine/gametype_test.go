// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// scriptGame is a game that sends greet, then answers lines by the replies map.
type scriptGame struct {
	ln  net.Listener
	mu  sync.Mutex
	got []string
}

func newScriptGame(t *testing.T, greet string, replies map[string]string) *scriptGame {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &scriptGame{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte(greet))
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			l := strings.TrimRight(sc.Text(), "\r")
			g.mu.Lock()
			g.got = append(g.got, l)
			g.mu.Unlock()
			if r, ok := replies[l]; ok {
				c.Write([]byte(r))
			}
		}
	}()
	return g
}

func (g *scriptGame) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

func (g *scriptGame) received(s string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, l := range g.got {
		if l == s {
			return true
		}
	}
	return false
}

func sessionGameType(e *Engine, id string) (info SessionInfo) {
	_ = e.Do(func() {
		if s := e.sessions[id]; s != nil {
			info = s.info()
		}
	})
	return
}

// The welcome text names the server: the session's game type and family follow, and the window
// hears of it (SessionInfo).
func TestGameTypeFromBanner(t *testing.T) {
	g := newScriptGame(t, "Welcome to PennMUSH 1.8.8 patchlevel 0\r\n", nil)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "penn", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "detected", func() bool { return sessionGameType(e, info.ID).GameType == "pennmush" })
	got := sessionGameType(e, info.ID)
	if got.GameFamily != "mush" || got.GameTypeSource != "banner" || got.GameTypeName != "PennMUSH" {
		t.Fatalf("%+v", got)
	}
	// the tab's choice wins for this connection; auto goes back to detection
	if err := e.SetGameType(info.ID, "cobramush"); err != nil {
		t.Fatal(err)
	}
	if got := sessionGameType(e, info.ID); got.GameType != "cobramush" || got.GameTypeSource != "user" || got.GameTypeDetected != "pennmush" {
		t.Fatalf("%+v", got)
	}
	if err := e.SetGameType(info.ID, "klingon"); err == nil {
		t.Fatal("unknown type taken")
	}
	if err := e.SetGameType(info.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := sessionGameType(e, info.ID); got.GameType != "pennmush" {
		t.Fatalf("%+v", got)
	}
}

// The world's game type wins from the start, and a saved world's new type reaches a live session.
func TestGameTypeWorldOverride(t *testing.T) {
	g := newScriptGame(t, "Welcome to PennMUSH\r\n", nil)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{ID: "w1", Name: "typhon", Host: "127.0.0.1", Port: g.port(), GameType: "cobramush"})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "banner seen", func() bool { return sessionGameType(e, info.ID).GameTypeDetected == "pennmush" })
	if got := sessionGameType(e, info.ID); got.GameType != "cobramush" || got.GameTypeSource != "world" || got.GameTypeConfidence != 1 {
		t.Fatalf("%+v", got)
	}
	e.SetWorldGameType("w1", "evennia")
	if got := sessionGameType(e, info.ID); got.GameType != "evennia" || got.GameTypeSource != "world" {
		t.Fatalf("%+v", got)
	}
	e.SetWorldGameType("w1", "")
	if got := sessionGameType(e, info.ID); got.GameType != "pennmush" {
		t.Fatalf("%+v", got)
	}
}

// After the login, a game that said nothing of itself is asked think [version()]; the answer is
// read and hidden.
func TestGameTypeProbeAfterLogin(t *testing.T) {
	old := gameTypeProbeDelay
	gameTypeProbeDelay = 10 * time.Millisecond
	t.Cleanup(func() { gameTypeProbeDelay = old })
	g := newScriptGame(t, "Welcome!\r\n", map[string]string{
		"think WPMU-GT1:[version()]": "WPMU-GT1:CobraMUSH v1.0.0 [2026]\r\nYou are in a room.\r\n",
	})
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "cobra", Host: "127.0.0.1", Port: g.port(), Character: "Bob", Password: "pw",
		LoginTemplate: "co {name} {password}"})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "probe answered", func() bool { return sessionGameType(e, info.ID).GameType == "cobramush" })
	if !g.received("co Bob pw") {
		t.Fatal("no login")
	}
	eventually(t, r, "the line after the answer", func() bool { return r.has("You are in a room.") })
	if r.has("WPMU-GT1") {
		t.Fatalf("probe answer shown:\n%s", r.dump())
	}
	if got := sessionGameType(e, info.ID); got.GameTypeSource != "probe" || got.GameFamily != "mush" {
		t.Fatalf("%+v", got)
	}
}

// A world a relay holds answers GameType, and lua/js session.gameType, from what the relay settled,
// by its key and by its tab; a direct world is unchanged; an unknown one is empty, not a panic.
func TestAttachedGameType(t *testing.T) {
	e, _ := newEngine(t)
	attachWorld(t, e, "cobramush")
	_ = e.Do(func() {
		for _, id := range []string{attKeyT, attTab} {
			g, ok := e.GameType(id)
			if !ok || g.Type != "cobramush" || g.Family != "mush" || g.Source != "banner" || g.Name == "" {
				t.Errorf("%s: %+v %v", id, g, ok)
			}
			if lg := (luaHost{e: e, w: id}).GameType(id); lg.Type != "cobramush" || lg.Family != "mush" {
				t.Errorf("lua %s: %+v", id, lg)
			}
			if jg := (jsSessions{e: e}).GameType(id); jg.Type != "cobramush" || jg.Family != "mush" {
				t.Errorf("js %s: %+v", id, jg)
			}
			if err := e.setGameType(id, "pennmush"); err == nil || !strings.Contains(err.Error(), "relay") {
				t.Errorf("set on %s: %v", id, err)
			}
		}
		if g, ok := e.GameType("nowhere"); ok || g.Type != "" {
			t.Errorf("unknown: %+v %v", g, ok)
		}
	})
}

// An attached world whose type is not known answers an empty result.
func TestAttachedGameTypeUnknown(t *testing.T) {
	e, _ := newEngine(t)
	attachWorld(t, e, "")
	_ = e.Do(func() {
		g, ok := e.GameType(attTab)
		if !ok || g.Type != "" || g.Family != "" {
			t.Errorf("%+v %v", g, ok)
		}
	})
}

// The game says what it is over GMCP (GNext.Core.Welcome's server name): the session's type follows.
func TestGameTypeFromGMCPWelcome(t *testing.T) {
	sb := "\xff\xfa\xc9GNext.Core.Welcome {\"edition\":1,\"server\":{\"name\":\"CobraMUSH\",\"version\":\"1.0\"},\"limits\":{}}\xff\xf0"
	g := newScriptGame(t, "\xff\xfb\xc9"+sb+"hello\r\n", nil)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "cobra", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "detected", func() bool { return sessionGameType(e, info.ID).GameType == "cobramush" })
	if got := sessionGameType(e, info.ID); got.GameTypeSource != "gmcp" || got.GameFamily != "mush" {
		t.Fatalf("%+v", got)
	}
}

// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// loginGame is a fake MUSH that accepts any number of connections: it greets with a login screen,
// echoes think, and answers "connect Bob pw123" with a welcome and anything else with a refusal.
// It records every line it received.
type loginGame struct {
	mu    sync.Mutex
	lines []string
	conns int
}

func (g *loginGame) saw() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.lines...)
}

func startLoginGame(t *testing.T) (*loginGame, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	g := &loginGame{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			g.mu.Lock()
			g.conns++
			g.mu.Unlock()
			go func() {
				defer c.Close()
				c.Write([]byte("Welcome to the test game. Use connect <name> <password>.\r\n"))
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					l := strings.TrimRight(sc.Text(), "\r")
					g.mu.Lock()
					g.lines = append(g.lines, l)
					g.mu.Unlock()
					switch {
					case l == "connect Bob pw123":
						c.Write([]byte("Welcome back, Bob.\r\n"))
					case strings.HasPrefix(l, "connect "):
						c.Write([]byte("Either that player does not exist, or has a different password.\r\n"))
					case strings.HasPrefix(l, "think "):
						c.Write([]byte(strings.TrimPrefix(l, "think ") + "\r\n"))
					}
				}
			}()
		}
	}()
	return g, ln.Addr().(*net.TCPAddr).Port
}

const clientLevelManifest = `{"format":1,"id":"dev/someone/clientpkg","kind":"extension","version":"1.0.0","title":"Client level","scope":"global",
"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],
"permissions":[{"name":"waypointmu-engine/ui:screen","reason":"screen"},{"name":"send","reason":"x"},{"name":"lines","reason":"x"},
{"name":"waypointmu-engine/worlds:session","reason":"x"},{"name":"waypointmu-engine/session:reconnect","reason":"x"}],
"entries":[{"lang":"js","file":"main.js","priority":1}]}`

const clientLevelMain = `export function start() {
  const post = (data, world) => wpmu.screen.post("ced", data, world);
  wpmu.screen.register({ id: "ced", title: "Client level", page: "page.html", command: "objedit", families: ["mush"],
    open: (arg, world) => wpmu.screen.show("ced", world).then(() => post({ t: "open", arg, world }, world)),
    message: async (m, world) => {
      try {
        if (m.t === "ask") post({ t: "asked", ok: await wpmu.perm.request(m.cap, "test") }, world);
        else if (m.t === "cap") post({ t: "cap", lines: await wpmu.sessions.capture(world, ["think hello"]) }, world);
        else if (m.t === "relogin") {
          await wpmu.session.reconnect({ world, login: { user: m.user, password: m.password } });
          post({ t: "relogin", ok: true }, world);
        }
      } catch (e) { post({ t: "error", message: e.message }, world); }
    } });
}`

func (s screenTest) permQuestion(cap string) {
	s.t.Helper()
	eventually(s.t, s.r, "a question about "+cap, func() bool {
		for _, q := range s.e.PendingPermissions() {
			if q.Cap == cap {
				return true
			}
		}
		return false
	})
	for _, q := range s.e.PendingPermissions() {
		if q.Cap == cap {
			if err := s.e.AnswerPermission(q.ID, "once"); err != nil {
				s.t.Fatal(err)
			}
		}
	}
}

func (s screenTest) send(pkg, id string, v any) {
	s.t.Helper()
	b, _ := json.Marshal(v)
	if err := s.e.ScreenMessage("mush", pkg, id, string(b)); err != nil {
		s.t.Fatal(err)
	}
}

// A client-level extension (one realm for the whole client) offers a screen that is every world's:
// the window lists it with no world, /objedit and /edit open it for the world they were typed in,
// the page's messages arrive with the world its frame is in, and replies go back to that world.
// With the screen's page, the world's quiet read and a login again as another account.
func TestClientLevelScreenAndSessions(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"mudpackage.json": clientLevelManifest, "main.js": clientLevelMain, "page.html": "<p>cl</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const pkg, id = "dev/someone/clientpkg", "ced"
	game, port := startLoginGame(t)
	s := newScreenEngine(t, true)
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("mush|game|Welcome to the test game") })
	if err := s.e.SetGameType("mush", "pennmush"); err != nil {
		t.Fatal(err)
	}
	s.link("mush", dir)
	s.e.PlayerSend("mush", "/package -g -e dev/someone/clientpkg")
	eventually(t, s.r, "the offer", func() bool { return len(s.e.Screens()) == 1 })
	got := s.e.Screens()[0]
	if got.Session != "" || got.Package != pkg || got.Command != "objedit" {
		t.Fatalf("a client-level screen is listed with no world: %+v", got)
	}
	if page, err := s.e.ScreenPage("mush", pkg, id); err != nil || page != "<p>cl</p>" {
		t.Fatalf("page %q %v", page, err)
	}

	// /edit #12 opens it for the world it was typed in
	s.e.PlayerSend("mush", "/edit #12/DESC")
	s.allow()
	o := s.answer("open", 0)
	if o["arg"] != "#12/DESC" || o["world"] != "mush" {
		t.Fatalf("open %v", o)
	}
	if ev := s.r.named("screen-show"); len(ev) != 1 || ev[0].(map[string]any)["session"] != "mush" {
		t.Fatalf("show %v", ev)
	}
	if ok, err := s.e.OpenScreen("mush", id, ""); !ok || err != nil {
		t.Fatalf("OpenScreen %v %v", ok, err)
	}
	// a message from a frame in a world that does not exist is dropped
	s.send(pkg, id, map[string]any{"t": "ask", "cap": "worlds:session"})
	s.permQuestion("worlds:session")
	if a := s.answer("asked", 0); a["ok"] != true {
		t.Fatalf("asked %v", a)
	}
	before := len(s.r.named("screen-message"))
	b, _ := json.Marshal(map[string]any{"t": "ask", "cap": "worlds:session"})
	_ = s.e.ScreenMessage("nowhere", pkg, id, string(b))
	time.Sleep(150 * time.Millisecond)
	if n := len(s.r.named("screen-message")); n != before {
		t.Fatalf("a message from a world that does not exist was answered (%d)", n)
	}

	// the quiet read by name (send and lines were allowed with the link)
	s.send(pkg, id, map[string]any{"t": "cap"})
	c := s.answer("cap", 0)
	if b, _ := json.Marshal(c["lines"]); !strings.Contains(string(b), "hello") {
		t.Fatalf("capture %v", c)
	}

	// log in again as an account: the line goes to the game once, nothing shows on screen
	s.send(pkg, id, map[string]any{"t": "ask", "cap": "session:reconnect"})
	s.permQuestion("session:reconnect")
	s.send(pkg, id, map[string]any{"t": "relogin", "user": "Bob", "password": "pw123"})
	r := s.answer("relogin", 0)
	if r["ok"] != true {
		t.Fatalf("relogin %v\n%s", r, s.r.dump())
	}
	if saw := game.saw(); saw[len(saw)-1] != "connect Bob pw123" || game.conns != 2 {
		t.Fatalf("the game saw %v over %d connections", saw, game.conns)
	}
	if strings.Contains(s.r.dump(), "pw123") {
		t.Fatalf("the password reached the screen or the output:\n%s", s.r.dump())
	}
	// a refused login is an error without the password in it
	s.send(pkg, id, map[string]any{"t": "relogin", "user": "Eve", "password": "wrongpw"})
	e := s.answer("error", 0)
	if m, _ := e["message"].(string); !strings.Contains(m, "refused") || strings.Contains(m, "wrongpw") {
		t.Fatalf("error %v", e)
	}
	if strings.Contains(s.r.dump(), "wrongpw") {
		t.Fatalf("the password reached the output:\n%s", s.r.dump())
	}
}

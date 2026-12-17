// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/perm"
)

// multiGame accepts any number of connections; greet is written to each, and every line received
// is recorded (with the connection's number).
type multiGame struct {
	ln    net.Listener
	greet string
	mu    sync.Mutex
	got   []string
	conns []net.Conn
}

func newMultiGame(t *testing.T, greet string) *multiGame {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &multiGame{ln: ln, greet: greet}
	t.Cleanup(func() {
		ln.Close()
		g.mu.Lock()
		for _, c := range g.conns {
			c.Close()
		}
		g.mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			g.mu.Lock()
			g.conns = append(g.conns, c)
			n := len(g.conns)
			g.mu.Unlock()
			_, _ = c.Write([]byte(greet))
			go func() {
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					g.mu.Lock()
					g.got = append(g.got, string(rune('0'+n))+":"+strings.TrimRight(sc.Text(), "\r"))
					g.mu.Unlock()
				}
			}()
		}
	}()
	return g
}

func (g *multiGame) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

func (g *multiGame) has(s string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, l := range g.got {
		if l == s || strings.HasSuffix(l, s[2:]) && l[:2] == s[:2] {
			return true
		}
	}
	return false
}

func (g *multiGame) closeAll() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, c := range g.conns {
		c.Close()
	}
}

// A login template sends its lines (name and password substituted) instead of TF's login hook,
// and Reconnect logs in again with the same world.
func TestLoginTemplateAndReconnect(t *testing.T) {
	g := newMultiGame(t, "Welcome.\r\n")
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: g.port(), Character: "alice", Password: "pw",
		LoginTemplate: "{name}\n{password}"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "template login", func() bool { return g.has("1:alice") && g.has("1:pw") })
	g.closeAll()
	eventually(t, r, "ended", func() bool { ss, _ := e.Sessions(); return len(ss) == 1 && ss[0].State == "ended" })
	info, err := e.Reconnect("w")
	if err != nil || info.ID != "w" {
		t.Fatalf("reconnect %+v %v", info, err)
	}
	eventually(t, r, "login again", func() bool { return g.has("2:alice") && g.has("2:pw") })
	if strings.Contains(r.dump(), "|pw") {
		t.Fatal("the password was echoed")
	}
}

func TestLoginTemplateNormalises(t *testing.T) {
	for in, want := range map[string]string{"": "", "connect {name} {password}": "", "  connect  {name}   {password} ": "", "{name}\n{password}": "{name}\n{password}"} {
		if got := loginTemplate(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := loginLines(`{name}\n{password}`, "a", "b"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("%v", got)
	}
}

// MXP: option 91 is accepted, a secure <send> becomes a link span, and SendLink sends its text to
// the game (never through TinyFugue).
func TestMXPSendLink(t *testing.T) {
	g := newMultiGame(t, "\xff\xfb\x5b"+"Hi\r\n\x1b[1z<send href=\"look here\">a link</send>\r\n")
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "m", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "link line", func() bool { return r.has("m|game|a link") })
	found := false
	for _, b := range r.named("lines") {
		for _, l := range b.([]any) {
			for _, s := range l.(map[string]any)["spans"].([]any) {
				m := s.(map[string]any)
				if m["s"] == "a link" && m["link"] == "look here" && m["linkKind"] == "send" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("no send link span: %v", r.named("lines"))
	}
	if strings.Contains(r.dump(), "<send") {
		t.Fatal("markup shown as text")
	}
	if err := e.SendLink("m", "/echo not tf"); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "sent literally", func() bool { return g.has("1:/echo not tf") })
	if r.has("|system|not tf") {
		t.Fatal("a link ran a TF command")
	}
}

// History is kept per world on disk and survives a restart; passwords are not kept.
func TestPersistentHistory(t *testing.T) {
	g := newMultiGame(t, "Hi\r\n")
	dir := t.TempDir()
	mk := func() (*Engine, *recorder) {
		r := &recorder{}
		e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), NoRC: true, HistoryDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		e.Start()
		t.Cleanup(e.Close)
		return e, r
	}
	e, r := mk()
	if _, err := e.Connect(WorldSpec{ID: "w1", Name: "h", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "connected", func() bool { return r.has("% Connected") })
	for _, s := range []string{"look", "connect alice secret", "say hi"} {
		if err := e.RecordHistory("h", s); err != nil {
			t.Fatal(err)
		}
	}
	e2, r2 := mk()
	if _, err := e2.Connect(WorldSpec{ID: "w1", Name: "h", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r2, "connected", func() bool { return r2.has("% Connected") })
	p, err := e2.History("h", "", HistoryOpts{})
	if err != nil || p.Total != 2 || p.Entries[0].Text != "say hi" || p.Entries[1].Text != "look" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "w-w1.ndjson")); err != nil {
		t.Fatal(err)
	}
}

// A package's question goes to the window; the answer comes back, and "always" is remembered.
func TestPermissionPrompt(t *testing.T) {
	r := &recorder{}
	pf := filepath.Join(t.TempDir(), "grants.json")
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), NoRC: true, PermFile: pf})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	var got []bool
	p := perm.Principal{Kind: perm.WorldPkg, ID: "nexus-ui", World: "w"}
	_ = e.Do(func() {
		e.scr().pm.Request(p, perm.Net("maps.example"), "the map", func(ok bool) { got = append(got, ok) })
	})
	eventually(t, r, "prompt", func() bool { return len(r.named("perm-ask")) == 1 })
	qs := e.PendingPermissions()
	if len(qs) != 1 || qs[0].Cap != "net:maps.example" || qs[0].Subject != "nexus-ui" {
		t.Fatalf("%+v", qs)
	}
	if err := e.AnswerPermission(qs[0].ID, "always"); err != nil {
		t.Fatal(err)
	}
	if err := e.AnswerPermission(qs[0].ID, "deny"); err == nil {
		t.Fatal("answered twice")
	}
	_ = e.Do(func() {})
	if len(got) != 1 || !got[0] {
		t.Fatalf("answers %v", got)
	}
	if gs := e.Grants(); len(gs) != 1 || gs[0].Cap != "net:maps.example" {
		t.Fatalf("grants %+v", gs)
	}
	if b, err := os.ReadFile(pf); err != nil || !strings.Contains(string(b), "maps.example") {
		t.Fatalf("grants file %s %v", b, err)
	}
	if err := e.RevokeGrant(e.Grants()[0]); err != nil || len(e.Grants()) != 0 {
		t.Fatalf("revoke %v", err)
	}
}

// The GUI's startup files: ~/.wpmurc then ~/.wpmu/gui.rc (clientrc before), created as commented starters, with
// %wpmu_front set first; ~/.tfrc is never read.
func TestStartupFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WPMU_HOME", "")
	if err := os.WriteFile(filepath.Join(home, ".tfrc"), []byte("/set from_tfrc=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	for _, p := range []string{filepath.Join(home, ".wpmurc"), filepath.Join(home, ".wpmu", "gui.rc")} {
		if b, err := os.ReadFile(p); err != nil || !strings.Contains(string(b), `wpmu_front =~ "gui"`) {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if e.Var("from_tfrc") != "" {
		t.Fatal("~/.tfrc was read")
	}
	if e.Var("wpmu_front") != "gui" {
		t.Fatalf("wpmu_front %q", e.Var("wpmu_front"))
	}
	// a guarded block in the shared file runs
	if err := os.WriteFile(filepath.Join(home, ".wpmurc"), []byte(`/if (wpmu_front =~ "gui") /set gui_seen=1%; /endif`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r2 := &recorder{}
	e2, err := New(Options{Emit: r2, Version: "test", Home: home})
	if err != nil {
		t.Fatal(err)
	}
	e2.Start()
	defer e2.Close()
	if e2.Var("gui_seen") != "1" {
		t.Fatal("guarded block skipped")
	}
}

// /log writes a world's output to a file (TinyFugue's logging).
func TestLog(t *testing.T) {
	g := newMultiGame(t, "Hi there\r\n")
	e, r := newEngine(t)
	f := filepath.Join(t.TempDir(), "game.log")
	if _, err := e.Connect(WorldSpec{Name: "l", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("l|game|Hi there") })
	e.Head().SendLine("l", "/log -w "+f)
	e.Head().SendLine("l", "/echo -w logged line")
	g.mu.Lock()
	_, _ = g.conns[0].Write([]byte("after log\r\n"))
	g.mu.Unlock()
	eventually(t, r, "after", func() bool { return r.has("l|game|after log") })
	e.Head().SendLine("l", "/log off")
	eventually(t, r, "file", func() bool { b, _ := os.ReadFile(f); return strings.Contains(string(b), "after log") })
}

// /reconnect (waypointmu lang/tf) reaches an unnamed world, which TF forgets when it ends, at the
// same address and in the same tab; a world that is still connected is left alone.
func TestReconnectCommandUnnamedWorld(t *testing.T) {
	g := newMultiGame(t, "Welcome.\r\n")
	e, r := newEngine(t)
	e.Head().SendLine("", "/connect 127.0.0.1 "+strconv.Itoa(g.port()))
	eventually(t, r, "connected", func() bool {
		ss, _ := e.Sessions()
		return len(ss) == 1 && ss[0].ID == "(unnamed1)" && ss[0].State == "connected"
	})
	e.Head().SendLine("(unnamed1)", "/reconnect")
	eventually(t, r, "still connected", func() bool { return r.has("(unnamed1) is still connected; /dc first") })
	g.closeAll()
	eventually(t, r, "ended", func() bool { ss, _ := e.Sessions(); return len(ss) == 1 && ss[0].State == "ended" })
	e.Head().SendLine("(unnamed1)", "/reconnect")
	eventually(t, r, "reconnected in the same tab", func() bool {
		g.mu.Lock()
		n := len(g.conns)
		g.mu.Unlock()
		ss, _ := e.Sessions()
		return n == 2 && len(ss) == 1 && ss[0].ID == "(unnamed1)" && ss[0].State == "connected"
	})
}

var _ = time.Second

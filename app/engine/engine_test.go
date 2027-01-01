// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// recorder is the window: every event as the JSON Wails would deliver.
type recorder struct {
	mu   sync.Mutex
	evs  []rec
	text []string // the text of every line, in order
}

type rec struct {
	name string
	data any
}

func (r *recorder) Emit(name string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		panic(name + ": " + err.Error())
	}
	var v any
	_ = json.Unmarshal(b, &v)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evs = append(r.evs, rec{name, v})
	if name == "lines" {
		for _, l := range v.([]any) {
			m := l.(map[string]any)
			var sb strings.Builder
			for _, s := range m["spans"].([]any) {
				sb.WriteString(s.(map[string]any)["s"].(string))
			}
			r.text = append(r.text, m["session"].(string)+"|"+m["kind"].(string)+"|"+sb.String())
		}
	}
}

func (r *recorder) has(sub string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.text {
		if strings.Contains(t, sub) {
			return true
		}
	}
	return false
}

func (r *recorder) dump() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.text, "\n")
}

func (r *recorder) named(n string) []any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []any
	for _, e := range r.evs {
		if e.name == n {
			out = append(out, e.data)
		}
	}
	return out
}

func eventually(t *testing.T, r *recorder, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s\noutput:\n%s", what, r.dump())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// fakeGame is a line-based game: it greets, records what it receives, and answers "look".
type fakeGame struct {
	ln   net.Listener
	mu   sync.Mutex
	got  []string
	conn net.Conn
}

func newFakeGame(t *testing.T) *fakeGame {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &fakeGame{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		g.mu.Lock()
		g.conn = c
		g.mu.Unlock()
		c.Write([]byte("Welcome to the \x1b[1;31mtest\x1b[0m game.\r\nThe hull is breached.\r\n"))
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			l := strings.TrimRight(sc.Text(), "\r")
			g.mu.Lock()
			g.got = append(g.got, l)
			g.mu.Unlock()
			switch l {
			case "look":
				c.Write([]byte("Bridge\r\nYou see a viewscreen.\r\n"))
			case "quit":
				c.Write([]byte("Goodbye.\r\n"))
				c.Close()
				return
			}
		}
	}()
	return g
}

func (g *fakeGame) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

func (g *fakeGame) received(s string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, l := range g.got {
		if l == s {
			return true
		}
	}
	return false
}

func newEngine(t *testing.T) (*Engine, *recorder) {
	t.Helper()
	r := &recorder{}
	home := t.TempDir()
	e, err := New(Options{Emit: r, Version: "test", Home: home, NoRC: true, HTTP: offlineHTTP()})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return e, r
}

// Connect, output with colours through the head, typed input reaching the game, a TF trigger, a
// gag, Lua and JavaScript in the dispatch after TF, and the disconnect.
func TestPlayAGame(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != "test_game" || info.State == "ended" {
		t.Fatalf("info %+v", info)
	}
	eventually(t, r, "greeting", func() bool { return r.has("test_game|game|Welcome to the test game.") })

	// the colour survived as spans
	found := false
	for _, b := range r.named("lines") {
		for _, l := range b.([]any) {
			for _, s := range l.(map[string]any)["spans"].([]any) {
				m := s.(map[string]any)
				if m["s"] == "test" && m["b"] == true && m["fg"] == float64(1) {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("no bold red span in %+v", r.named("lines"))
	}

	// typed input goes to the game; TF commands run
	e.Head().SendLine("test_game", "look")
	eventually(t, r, "look answered", func() bool { return g.received("look") && r.has("|game|You see a viewscreen.") })

	// a TF trigger and a gag
	e.Head().SendLine("test_game", `/def -t"Bridge" bridge_seen = /echo -w%{world_name} Arrived on the bridge`)
	e.Head().SendLine("test_game", `/def -ag -t"*viewscreen*" hide_screen`)
	e.Head().SendLine("test_game", "look")
	eventually(t, r, "trigger fired", func() bool { return r.has("test_game|system|Arrived on the bridge") })
	time.Sleep(100 * time.Millisecond)
	n := strings.Count(r.dump(), "You see a viewscreen.")
	if n != 1 {
		t.Fatalf("the gag did not hide the second viewscreen line (%d)\n%s", n, r.dump())
	}

	// Lua after TF: a trigger and an alias at the send boundary
	e.Head().SendLine("test_game", `/lua wpmu.trigger{match = "Bridge", fn = function() wpmu.echo("lua saw the bridge") end}`)
	e.Head().SendLine("test_game", `/lua wpmu.alias{match = "l", fn = function() wpmu.send("look") end}`)
	e.Head().SendLine("test_game", "l")
	eventually(t, r, "lua trigger", func() bool { return r.has("lua saw the bridge") })

	// JavaScript: the console realm of the world
	e.Head().SendLine("test_game", `/js wpmu.log.info("js says " + (6*7))`)
	eventually(t, r, "js console", func() bool { return r.has("js says 42") })

	// the window's scrollback holds the world's lines
	sb := e.Scrollback("test_game", 0, 100)
	if len(sb) == 0 || sb[0].Session != "test_game" {
		t.Fatalf("scrollback %+v", sb)
	}
	if got := e.Scrollback("test_game", sb[len(sb)-1].Seq, 1); len(got) != 1 || got[0].Seq != sb[len(sb)-2].Seq {
		t.Fatalf("paging %+v", got)
	}

	// the game closes the connection: the session ends and stays until dismissed
	e.Head().SendLine("test_game", "quit")
	eventually(t, r, "ended", func() bool {
		ss, _ := e.Sessions()
		return len(ss) == 1 && ss[0].State == "ended"
	})
	if err := e.Dismiss("test_game"); err != nil {
		t.Fatal(err)
	}
	if ss, _ := e.Sessions(); len(ss) != 0 {
		t.Fatalf("sessions after dismiss %+v", ss)
	}
	eventually(t, r, "session-removed", func() bool { return len(r.named("session-removed")) == 1 })
}

// The console: a line typed with no world runs as TF; its output has no session.
func TestConsole(t *testing.T) {
	e, r := newEngine(t)
	e.Head().SendLine("", "/echo hello console")
	eventually(t, r, "echo", func() bool { return r.has("|system|hello console") })
	ls := e.ConsoleLines(0)
	if len(ls) == 0 || ls[len(ls)-1].Text() != "hello console" {
		t.Fatalf("console %+v", ls)
	}
	if e.Var("version") == "" {
		t.Fatal("no version variable")
	}
}

// The engine's library loads with nothing installed and nothing to download; a developer's cairn-gtf
// is found in $WPMU_SCRIPTLIBS.
func TestLibraries(t *testing.T) {
	t.Setenv("WPMU_SCRIPTLIBS", "")
	home := t.TempDir()
	if d, ok := findLib(home, "cairn-gtf"); ok {
		t.Fatalf("found %q in an empty home", d)
	}
	dev := t.TempDir()
	files := filepath.Join(dev, "cairn-gtf", "files")
	if err := os.MkdirAll(files, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "cairn-gtf.tf"), []byte(";\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WPMU_SCRIPTLIBS", dev)
	if d, _ := findLib(home, "cairn-gtf"); d != files {
		t.Fatalf("dev lib %q", d)
	}
	t.Setenv("WPMU_SCRIPTLIBS", "")
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	eventually(t, r, "boot-done", func() bool { return len(r.named("boot-done")) == 1 })
	eventually(t, r, "the library", func() bool { return r.has("stdlib.tf") })
	if r.has("tf-lib") {
		t.Fatalf("tf-lib is named:\n%s", r.dump())
	}
}

func TestWorldName(t *testing.T) {
	for in, want := range map[WorldSpec]string{
		{Name: "Star Trek", Host: "h", Port: 1}: "Star_Trek",
		{Host: "example.org", Port: 4201}:       "example.org:4201",
		{Name: `a;b%c`, Host: "h", Port: 1}:     "a_b_c",
	} {
		if got := WorldName(in); got != want {
			t.Errorf("%+v: %q, want %q", in, got, want)
		}
	}
}

// No program carries TF script: where no cairn-gtf is installed, the tests run on the engine's own
// gtflib, from the module go.mod names.
func init() {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/waypointmu/gtfparser2/v2").Output()
	if err != nil {
		panic(err)
	}
	testStdLib = filepath.Join(strings.TrimSpace(string(out)), "gtflib")
}

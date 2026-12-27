// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/diaglog"
	"github.com/waypointmu/waypointmu/ledger"
)

func TestDiagLogFromTheEngine(t *testing.T) {
	data := t.TempDir() // never the user's ~/.wpmu
	l := diaglog.Open(diaglog.Config{Dir: diaglog.Dir(data), Front: DiagFront, Level: diaglog.Normal, Version: "test"})
	t.Cleanup(l.Close)
	g := newFakeGame(t)
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), DataDir: data, NoRC: true, Diag: l})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	text := func() string {
		b, _ := os.ReadFile(l.Path())
		return string(b)
	}
	waitFor := func(want string) string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			if s := text(); strings.Contains(s, want) {
				return s
			}
			if time.Now().After(deadline) {
				t.Fatalf("%q not in the log:\n%s", want, text())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	if _, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port(), Password: "sekrit-pass"}); err != nil {
		t.Fatal(err)
	}
	waitFor("INFO  conn    test_game: connected to 127.0.0.1 ")
	e.DevTools().Log(devtools.LogEntry{Level: devtools.LevelError, Source: "lua", Session: "test_game", Text: "failed with sekrit-pass in it"})
	s := waitFor("ERROR script  test_game: [lua] failed with " + diaglog.Hidden + " in it")
	if strings.Contains(s, "sekrit-pass") {
		t.Fatalf("the world's password reached the disk:\n%s", s)
	}

	e.Exec("", "/diaglog level errors")
	eventually(t, r, "level recorded", func() bool { return r.has("% diaglog: level errors (recorded for this client).") })
	if v := ledger.Open(data).String(DiagFront, "diaglog"); v != "errors" {
		t.Fatalf("state.json: %q", v)
	}
	if l.Level() != diaglog.Errors {
		t.Fatalf("level %s", l.Level())
	}
	if err := e.SetDiagLevel(diaglog.Verbose); err != nil || l.Level() != diaglog.Verbose {
		t.Fatalf("SetDiagLevel: %v %s", err, l.Level())
	}
	e.Exec("", "/diaglog")
	eventually(t, r, "status", func() bool { return r.has("(being written)") })
}

// What a script's calls took is in /scripts timing and in the diagnostics log, with no text of
// what the game or the player said.
func TestDiagScriptTimings(t *testing.T) {
	data := t.TempDir()
	l := diaglog.Open(diaglog.Config{Dir: diaglog.Dir(data), Front: DiagFront, Level: diaglog.Normal, Version: "test"})
	t.Cleanup(l.Close)
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), DataDir: data, NoRC: true, Diag: l})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	e.Exec("", "/scripts timing")
	eventually(t, r, "none yet", func() bool { return r.has("% No script has run yet.") })
	e.Exec("", `/lua local typed = "my-own-words"`)
	e.Exec("", "/scripts timing")
	eventually(t, r, "timing", func() bool { return r.has("1 calls, average") })
	lines, err := l.Tail(100)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Join(lines, "\n")
	if !strings.Contains(s, "timing  lua:console") || strings.Contains(s, "my-own-words") {
		t.Fatalf("log:\n%s", s)
	}
}

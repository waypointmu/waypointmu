// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// Behaviour the help writers found missing in the WaypointMU Client: /limit, the TF status area,
// prompts, /saveworld's default file and /ver.

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// promptGame greets with a coloured line and a plain one, then sends a prompt (no newline).
func promptGame(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		c.Write([]byte("\x1b[31mred line\x1b[0m\r\nplain line\r\nHP 10> "))
		buf := make([]byte, 512)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func scrollText(e *Engine, id string) []string {
	var out []string
	for _, l := range e.Scrollback(id, 0, 100) {
		out = append(out, l.Text())
	}
	return out
}

// /limit filters the world's screen: the window's scrollback holds only the lines it lets
// through, -a keeps the lines with attributes, a limit nothing matches is refused as tf does,
// and /unlimit brings every line back.
func TestLimit(t *testing.T) {
	port := promptGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "g", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "lines", func() bool { return r.has("g|game|plain line") })

	e.Head().SendLine("g", "/limit -a")
	eventually(t, r, "limit -a", func() bool {
		got := strings.Join(scrollText(e, "g"), "|")
		return got == "red line"
	})
	if r.has("No lines matched") {
		t.Fatalf("/limit -a found no line\n%s", r.dump())
	}
	e.Head().SendLine("g", "/unlimit")
	eventually(t, r, "unlimit", func() bool { return strings.Contains(strings.Join(scrollText(e, "g"), "|"), "plain line") })

	e.Head().SendLine("g", "/limit -mglob plain*")
	eventually(t, r, "limit pattern", func() bool {
		ls := scrollText(e, "g")
		return len(ls) == 1 && ls[0] == "plain line"
	})
	e.Head().SendLine("g", "/limit -mglob nothing*")
	// the message is shown once the old filter is back (it was written while the new one hid it)
	eventually(t, r, "no match", func() bool {
		return strings.Contains(strings.Join(scrollText(e, "g"), "|"), "No lines matched criteria.")
	})
}

// A prompt (an unterminated line) goes to the window as a "prompt" event.
func TestPromptEvent(t *testing.T) {
	port := promptGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "g", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "prompt", func() bool {
		for _, p := range r.named("prompt") {
			if m, _ := p.(map[string]any); m["session"] == "g" && m["text"] == "HP 10> " {
				return true
			}
		}
		return false
	})
}

// /status_add fields reach the window's status bar as a "status" event; the internal fields the
// bar draws itself (world, more, active, clock) are left out.
func TestStatusFields(t *testing.T) {
	port := promptGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "g", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "connected", func() bool { return r.has("g|game|plain line") })
	e.Head().SendLine("g", `/set hp=42`)
	e.Head().SendLine("g", `/status_add -r0 "HP:" hp:4`)
	eventually(t, r, "status", func() bool {
		for _, s := range r.named("status") {
			m, _ := s.(map[string]any)
			if m["session"] != "g" {
				continue
			}
			var texts []string
			for _, f := range m["fields"].([]any) {
				fm := f.(map[string]any)
				if n := fm["name"].(string); n == "@world" || n == "@clock" || n == "@more" {
					t.Errorf("the bar's own field %s was sent", n)
				}
				texts = append(texts, strings.TrimSpace(fm["text"].(string)))
			}
			if strings.Contains(strings.Join(texts, " "), "HP: 42") {
				return true
			}
		}
		return false
	})
}

// A bare /saveworld writes the world list both clients share, worlds.tf in the data folder, not
// ~/tiny.world: WORLDFILE names it. A user with a ~/tiny.world and no worlds.tf keeps it.
func TestWorldFileIsShared(t *testing.T) {
	r := &recorder{}
	home, data := t.TempDir(), t.TempDir()
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: data, NoRC: true, TFLib: os.Getenv("TFLIBDIR")})
	if err != nil {
		t.Fatal(err)
	}
	m := e.in.FindMacro("WORLDFILE")
	if m == nil || m.Body != filepath.ToSlash(filepath.Join(data, "worlds.tf")) {
		t.Fatalf("WORLDFILE %+v", m)
	}

	home2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(home2, "tiny.world"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	e2, err := New(Options{Emit: r, Version: "test", Home: home2, DataDir: t.TempDir(), NoRC: true, TFLib: os.Getenv("TFLIBDIR")})
	if err != nil {
		t.Fatal(err)
	}
	if m := e2.in.FindMacro("WORLDFILE"); m != nil && strings.HasSuffix(m.Body, "worlds.tf") {
		t.Fatalf("a ~/tiny.world user was moved to %s", m.Body)
	}
}

// /ver is a shorthand for /version, which prints the client's version, the copyright and the engine line;
// %TFVERSION is the engine version. Nothing reports TinyFugue's release.
func TestVersionForVer(t *testing.T) {
	e, r := newEngine(t)
	e.Head().SendLine("", "/version")
	eventually(t, r, "version", func() bool { return r.has("Copyright") })
	text := func() string {
		var out []string
		for _, l := range e.ConsoleLines(0) {
			out = append(out, l.Text())
		}
		return strings.Join(out, " ")
	}
	joined := text()
	if i := strings.Index(joined, "% WaypointMU version"); i >= 0 {
		joined = joined[i:] // the banner above names the TinyFugue library
	}
	if !strings.Contains(joined, "% WaypointMU version test (desktop).") || strings.Contains(joined, "TinyFugue") ||
		strings.Contains(joined, "5.0 beta 8") || !strings.Contains(joined, "% Engine: waypointmu ") {
		t.Fatalf("/version = %q", joined)
	}
	n := strings.Count(joined, "Copyright (C) 2026 Rick Bird")
	e.Head().SendLine("", "/ver")
	eventually(t, r, "ver", func() bool { return strings.Count(text(), "Copyright (C) 2026 Rick Bird") > n })
	core := strings.TrimPrefix(e.coreVersion(), "v")
	e.Head().SendLine("", `/test echo(strcat("v=", version, "|app=", app_version, "|tf=", TFVERSION))`)
	eventually(t, r, "vars", func() bool { return r.has("|system|v=WaypointMU version test (desktop)|app=test|tf=" + core) })
}

// A prompt stays when the game prints a line after it (a bulletin board arriving while a program
// waits), and goes when the player sends a line.
func TestPromptSurvivesIncomingText(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		c.Write([]byte("hello\r\nCobraNet> "))
		time.Sleep(700 * time.Millisecond)
		c.Write([]byte("bulletin board news\r\n"))
		buf := make([]byte, 512)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}()
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "g", Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}); err != nil {
		t.Fatal(err)
	}
	prompts := func() (texts []string) {
		for _, p := range r.named("prompt") {
			if m, _ := p.(map[string]any); m["session"] == "g" {
				texts = append(texts, m["text"].(string))
			}
		}
		return
	}
	eventually(t, r, "the prompt", func() bool { return len(prompts()) > 0 })
	eventually(t, r, "the news", func() bool { return r.has("g|game|bulletin board news") })
	time.Sleep(200 * time.Millisecond)
	if got := prompts(); got[len(got)-1] != "CobraNet> " {
		t.Fatalf("the prompt went when text arrived: %q", got)
	}
	e.Head().SendLine("g", "q")
	eventually(t, r, "the prompt cleared", func() bool { got := prompts(); return got[len(got)-1] == "" })
}

// A prompt keeps the colours the game gave it, for the window's input bar.
func TestPromptKeepsItsColours(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		c.Write([]byte("hello\r\n\x1b[1;36mCobraNet\x1b[0m> "))
		buf := make([]byte, 512)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}()
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "g", Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "a coloured prompt", func() bool {
		for _, p := range r.named("prompt") {
			m, _ := p.(map[string]any)
			spans, _ := m["spans"].([]any)
			if m["session"] != "g" || m["text"] != "CobraNet> " || len(spans) == 0 {
				continue
			}
			first, _ := spans[0].(map[string]any)
			return first["fg"] != nil && first["b"] == true
		}
		return false
	})
}

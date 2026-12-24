// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/line"
)

// A fake telnet MUD for the prompt-marker tests (GA, EOR, no marker): it sends option offers, plays a
// script of byte segments (one TCP segment each, with a pause after), records everything the client
// sends back, and ends with a marker line so a test knows the whole script was handled.

type seg struct {
	b    string
	wait time.Duration // pause after the segment
}

type telMUD struct {
	t    *testing.T
	ln   net.Listener
	mu   sync.Mutex
	rx   []byte
	conn net.Conn
}

func (m *telMUD) port() int { return m.ln.Addr().(*net.TCPAddr).Port }

func (m *telMUD) received() string { m.mu.Lock(); defer m.mu.Unlock(); return string(m.rx) }

func (m *telMUD) send(s string) { m.mu.Lock(); c := m.conn; m.mu.Unlock(); c.Write([]byte(s)) }

// newTelMUD plays script once a client connects.
func newTelMUD(t *testing.T, script []seg) *telMUD {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := &telMUD{t: t, ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if tc, ok := c.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		m.mu.Lock()
		m.conn = c
		m.mu.Unlock()
		go func() {
			buf := make([]byte, 512)
			for {
				n, err := c.Read(buf)
				m.mu.Lock()
				m.rx = append(m.rx, buf[:n]...)
				m.mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
		for _, s := range script {
			c.Write([]byte(s.b))
			time.Sleep(max(s.wait, 15*time.Millisecond))
		}
	}()
	return m
}

// timeline is what the window was told about world g, in order: "L:text" for a game line, "P:text" for a prompt.
func timeline(r *recorder, g string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, ev := range r.evs {
		switch ev.name {
		case "lines":
			for _, l := range ev.data.([]any) {
				m := l.(map[string]any)
				if m["session"] != g || m["kind"] != "game" {
					continue
				}
				var sb strings.Builder
				for _, s := range m["spans"].([]any) {
					sb.WriteString(s.(map[string]any)["s"].(string))
				}
				out = append(out, "L:"+sb.String())
			}
		case "prompt":
			if m, _ := ev.data.(map[string]any); m["session"] == g {
				out = append(out, "P:"+m["text"].(string))
			}
		}
	}
	return out
}

// runTel connects the engine to a MUD playing script (prompt_wait set first when given) and returns what the
// window saw once the final "END" line arrived and things settled, with what the MUD received.
func runTel(t *testing.T, wait string, script []seg, then ...func(e *Engine, r *recorder, m *telMUD)) (tl []string, rx string, e *Engine, r *recorder) {
	t.Helper()
	script = append(script, seg{"END\r\n", 0})
	m := newTelMUD(t, script)
	e, r = newEngine(t)
	if wait != "" {
		e.Head().SendLine("", "/set prompt_wait="+wait)
	}
	if _, err := e.Connect(WorldSpec{Name: "g", Host: "127.0.0.1", Port: m.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the end marker", func() bool { return r.has("END") })
	for _, f := range then {
		f(e, r, m)
	}
	time.Sleep(120 * time.Millisecond)
	return timeline(r, "g"), m.received(), e, r
}

const (
	iac = "\xff"
	ga  = "\xff\xf9"
	eor = "\xff\xef"
)

func will(o byte) string { return string([]byte{255, 251, o}) }
func do(o byte) string   { return string([]byte{255, 253, o}) }

func TestTelnetPromptMarkers(t *testing.T) {
	type tc struct {
		name   string
		wait   string // prompt_wait: "30" proves the marker (not the timeout) ended the prompt
		script []seg
		want   []string
		rx     string // what the client must have answered (contains)
	}
	d := 400 * time.Millisecond // longer than a short prompt_wait
	cases := []tc{
		{"eor negotiated, IAC EOR ends the prompt", "30", []seg{{will(25), 50 * time.Millisecond}, {"Welcome\r\nHP> " + eor, 0}}, []string{"L:Welcome", "P:HP> ", "L:END"}, do(25)},
		{"eor never offered, no marker, timeout ends it", "0.15", []seg{{"Welcome\r\nHP> ", d}}, []string{"L:Welcome", "P:HP> ", "L:END"}, ""},
		{"IAC GA ends the prompt", "30", []seg{{"Welcome\r\nHP> " + ga, 0}}, []string{"L:Welcome", "P:HP> ", "L:END"}, ""},
		{"IAC EOR although EOR was never negotiated", "30", []seg{{"HP> " + eor, 0}}, []string{"P:HP> ", "L:END"}, ""},
		{"IAC GA although SGA/EOR were never negotiated, then SGA offered", "30", []seg{{"HP> " + ga, 50 * time.Millisecond}, {will(3), 50 * time.Millisecond}, {"MP> " + ga, 0}}, []string{"P:HP> ", "P:MP> ", "L:END"}, do(3)},
		{"SGA negotiated (server DO SGA) and GA still sent", "30", []seg{{do(3), 50 * time.Millisecond}, {"HP> " + ga, 0}}, []string{"P:HP> ", "L:END"}, string([]byte{255, 251, 3})},
		{"server asks DO EOR, client answers WILL EOR and EOR prompt works", "30", []seg{{do(25), 50 * time.Millisecond}, {"HP> " + eor, 0}}, []string{"P:HP> ", "L:END"}, string([]byte{255, 251, 25})},
		{"bare partial line, no terminator: timeout prompt", "0.15", []seg{{"Welcome\r\nHP> ", d}}, []string{"L:Welcome", "P:HP> ", "L:END"}, ""},
		{"bare partial line is not a prompt before the timeout", "30", []seg{{"Welcome\r\nHP> ", 300 * time.Millisecond}}, []string{"L:Welcome", "L:END"}, ""}, // END arrives on the same line: "HP> END"
		{"prompt then more text after a delay", "30", []seg{{"HP> " + ga, d}, {"You swing.\r\n", 0}}, []string{"P:HP> ", "L:You swing.", "L:END"}, ""},
		{"ANSI coloured prompt, EOR", "30", []seg{{"\x1b[1;36mHP\x1b[0m> " + eor, 0}}, []string{"P:HP> ", "L:END"}, ""},
		{"prompt split across segments", "30", []seg{{"H", 40 * time.Millisecond}, {"P> ", 40 * time.Millisecond}, {ga, 0}}, []string{"P:HP> ", "L:END"}, ""},
		{"split between IAC and GA", "30", []seg{{"HP> \xff", 60 * time.Millisecond}, {"\xf9", 0}}, []string{"P:HP> ", "L:END"}, ""},
		{"split between IAC and EOR", "30", []seg{{will(25), 50 * time.Millisecond}, {"HP> \xff", 60 * time.Millisecond}, {"\xef", 0}}, []string{"P:HP> ", "L:END"}, do(25)},
		{"split inside an IAC WILL EOR sequence, then a prompt", "30", []seg{{"\xff", 50 * time.Millisecond}, {"\xfb", 50 * time.Millisecond}, {"\x19HP> " + eor, 0}}, []string{"P:HP> ", "L:END"}, do(25)},
		{"CRLF lines before the prompt", "30", []seg{{"one\r\ntwo\r\nHP> " + ga, 0}}, []string{"L:one", "L:two", "P:HP> ", "L:END"}, ""},
		{"LF lines before the prompt", "30", []seg{{"one\ntwo\nHP> " + ga, 0}}, []string{"L:one", "L:two", "P:HP> ", "L:END"}, ""},
		{"doubled IAC is one data byte in a line", "30", []seg{{"a\xff\xffb\r\n", 0}}, []string{"L:a\u00ffb", "L:END"}, ""},
		{"doubled IAC inside a prompt, then GA", "30", []seg{{"x\xff\xff> " + ga, 0}}, []string{"P:x\u00ff> ", "L:END"}, ""},
		{"GA after a newline is no prompt and no blank line", "30", []seg{{"line\r\n" + ga, 0}}, []string{"L:line", "L:END"}, ""},
		{"two prompts in a row: the newer replaces the older", "30", []seg{{"A> " + ga, 60 * time.Millisecond}, {"B> " + ga, 0}}, []string{"P:A> ", "P:B> ", "L:END"}, ""},
		{"GA directly after GA (empty second prompt) changes nothing", "30", []seg{{"A> " + ga + ga, 0}}, []string{"P:A> ", "L:END"}, ""},
		{"prompt with trailing CR before GA", "30", []seg{{"HP> \r" + ga, 0}}, []string{"P:HP> ", "L:END"}, ""},
		{"NUL after CR in a line (telnet CR NUL)", "30", []seg{{"abc\r\x00\nHP> " + ga, 0}}, []string{"L:abc", "P:HP> ", "L:END"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tl, rx, _, _ := runTel(t, c.wait, c.script)
			if c.name == "bare partial line is not a prompt before the timeout" {
				// END is glued to the unterminated line: one line "HP> END" and no prompt
				if !reflect.DeepEqual(tl, []string{"L:Welcome", "L:HP> END"}) {
					t.Fatalf("got %q", tl)
				}
				return
			}
			if !reflect.DeepEqual(tl, c.want) {
				t.Fatalf("got %q want %q", tl, c.want)
			}
			if c.rx != "" && !strings.Contains(rx, c.rx) {
				t.Fatalf("client answered %q, want it to contain %q", rx, c.rx)
			}
		})
	}
}

// Negotiation alone: EOR offered gets DO, SGA offered gets DO, and nothing is answered twice.
func TestTelnetEORNegotiationReplies(t *testing.T) {
	_, rx, _, _ := runTel(t, "30", []seg{{will(25) + will(3), 80 * time.Millisecond}, {will(25), 80 * time.Millisecond}})
	if rx != do(25)+do(3) {
		t.Fatalf("client sent %q, want exactly DO EOR, DO SGA once each", rx)
	}
	// a server that never offers EOR gets no EOR negotiation from the client
	_, rx, _, _ = runTel(t, "30", []seg{{"hello\r\n", 50 * time.Millisecond}})
	if strings.Contains(rx, "\x19") {
		t.Fatalf("client volunteered an EOR option: %q", rx)
	}
}

// The prompt is cleared when the player sends a line, and a prompt colours reach the window.
func TestTelnetPromptClearedOnSend(t *testing.T) {
	tl, _, _, _ := runTel(t, "30", []seg{{"HP> " + ga, 0}}, func(e *Engine, r *recorder, m *telMUD) {
		eventually(t, r, "prompt", func() bool { return len(r.named("prompt")) == 1 })
		e.Head().SendLine("g", "look")
		eventually(t, r, "cleared", func() bool { return len(r.named("prompt")) == 2 })
	})
	if !reflect.DeepEqual(tl, []string{"L:END", "P:HP> ", "P:"}) && !reflect.DeepEqual(tl, []string{"P:HP> ", "L:END", "P:"}) {
		t.Fatalf("got %q", tl)
	}
}

// A relay-attached world's prompt line (flag set by the relay) comes out of the attached runner still
// flagged, with its colours, and is not kept as game history (/recall does not list prompts).
func TestAttachedPromptLineKeepsItsFlag(t *testing.T) {
	e, r, run, sh := attachedHistoryEngine(t)
	var out1, out2 []line.Line
	_ = e.Do(func() {
		run.Line(attKeyT, attLine("s1", 1, "a room"), true)
		p := attLine("s1", 2, "HP> ")
		p.Prompt = true
		out1 = run.Line(attKeyT, p, true)
		q := attLine("s1", 3, "MP> ")
		q.Prompt = true
		out2 = run.Line(attKeyT, q, true)
	})
	if len(out1) != 1 || !out1[0].Prompt || len(out1[0].Spans) == 0 || out1[0].Spans[0].Text != "HP> " {
		t.Fatalf("prompt line out: %+v", out1)
	}
	if len(out2) != 1 || !out2[0].Prompt || out2[0].Spans[0].Text != "MP> " {
		t.Fatalf("second prompt line out: %+v", out2)
	}
	e.AttachedTyped(attTab, "/recall -q 10")
	eventually(t, r, "recall", func() bool { return len(sh.gameText()) >= 1 })
	time.Sleep(100 * time.Millisecond)
	if got := strings.Join(sh.gameText(), "|"); got != "a room" {
		t.Fatalf("recall listed %q, want only the room line", got)
	}
}

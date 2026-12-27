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

// puebloGame is a game that sends the Pueblo banner, and then what it is told to once the client
// answers (or never, when the client does not).
type puebloGame struct {
	ln       net.Listener
	mu       sync.Mutex
	got      []string
	answered chan struct{}
	conn     net.Conn
}

func newPuebloGame(t *testing.T, afterReply string) *puebloGame {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &puebloGame{ln: ln, answered: make(chan struct{}, 1)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		g.mu.Lock()
		g.conn = c
		g.mu.Unlock()
		c.Write([]byte("This world is Pueblo 1.10 Enhanced.\r\n"))
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			l := strings.TrimRight(sc.Text(), "\r")
			g.mu.Lock()
			g.got = append(g.got, l)
			g.mu.Unlock()
			if strings.HasPrefix(l, "PUEBLOCLIENT") {
				c.Write([]byte(afterReply))
				select {
				case g.answered <- struct{}{}:
				default:
				}
			}
		}
	}()
	return g
}

func (g *puebloGame) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

func (g *puebloGame) sent(prefix string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, l := range g.got {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

func (g *puebloGame) write(s string) {
	g.mu.Lock()
	c := g.conn
	g.mu.Unlock()
	c.Write([]byte(s))
}

// scrollbackText is what the window would show for a session: the text of each line, with a mark
// where a span is a picture or a rule.
func scrollbackText(e *Engine, id string) []string {
	var out []string
	for _, l := range e.Scrollback(id, 0, 500) {
		var sb strings.Builder
		for _, s := range l.Spans {
			sb.WriteString(s.S)
			if s.Img != "" {
				sb.WriteString("{img " + s.Img + "}")
			}
			if s.Rule {
				sb.WriteString("{rule}")
			}
		}
		out = append(out, sb.String())
	}
	return out
}

// The game of a real PennMUSH login: after the reply it switches to purehtml, clears the text and
// sends every line ending in "<BR>\n", with a picture where the text art was. The window shows each
// line once, the picture as a picture, the rules as rules, and nothing from before the clear.
func TestPuebloPureHTMLLogin(t *testing.T) {
	const stream = "</xch_mudtext><img xch_mode=purehtml><xch_page clear=text>\n" +
		"Welcome to... M*U*S*H - mush.example.org 4201 and 4202 (ssl)<BR>\n<BR>\n" +
		"<img src=\"http://mush.example.org/mush.jpg\"><BR>\n<BR>\n" +
		"Running PennMUSH 1.8.7<BR>\nContact: mush@example.org<BR>\n<hr>\n" +
		"Use create &lt;name&gt; &lt;password&gt; to create a character.<BR>\n" +
		"Use QUIT to logout.<BR>\n<hr>\n"
	g := newPuebloGame(t, stream)
	e, _ := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "pueblo game", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Welcome to... M*U*S*H - mush.example.org 4201 and 4202 (ssl)", "",
		"[mush.jpg]{img http://mush.example.org/mush.jpg}", "",
		"Running PennMUSH 1.8.7", "Contact: mush@example.org", "{rule}",
		"Use create <name> <password> to create a character.", "Use QUIT to logout.", "{rule}",
	}
	deadline := time.Now().Add(5 * time.Second)
	var got []string
	for time.Now().Before(deadline) {
		if got = scrollbackText(e, info.ID); strings.Join(got, "\n") == strings.Join(want, "\n") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the window shows\n%q\nwant\n%q", got, want)
	}

	// text with no <br> is carried over and joined with the next line; when nothing more comes it
	// is shown anyway
	g.write("this line has no break\n")
	g.write("and goes on<BR>\n")
	g.write("this one is left hanging\n")
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got = scrollbackText(e, info.ID)
		if n := len(got); n >= 2 && got[n-1] == "this one is left hanging" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	n := len(got)
	if n < 2 || got[n-2] != "this line has no break and goes on" || got[n-1] != "this one is left hanging" {
		t.Fatalf("carried-over lines: %q", got)
	}
}

// With Pueblo off for the world the client does not answer the banner at all (the game never learns
// it is a Pueblo client) and the markup is shown as the text it is.
func TestPuebloOffForTheWorld(t *testing.T) {
	g := newPuebloGame(t, "")
	e, _ := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "pueblo off", Host: "127.0.0.1", Port: g.port(), Pueblo: "off"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	g.write("<b>bold</b> and &amp; stay text<BR>\n")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(scrollbackText(e, info.ID), "\n"), "stay text") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if g.sent("PUEBLOCLIENT") {
		t.Fatal("pueblo=off must not answer the banner")
	}
	got := strings.Join(scrollbackText(e, info.ID), "\n")
	if !strings.Contains(got, "This world is Pueblo 1.10 Enhanced.") || !strings.Contains(got, "<b>bold</b> and &amp; stay text<BR>") {
		t.Fatalf("with Pueblo off the markup is plain text:\n%s", got)
	}
}

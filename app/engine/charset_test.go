// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bytes"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// charsetGame is a game that speaks TELNET CHARSET: on connect it says WILL CHARSET and, once the
// client agrees (DO CHARSET), sends a REQUEST with the offered list. It then sends text in the
// charset the client accepted (or raw Latin-1 bytes when it never negotiates) and records what it
// is sent.
type charsetGame struct {
	ln        net.Listener
	mu        sync.Mutex
	reply     []byte // the client's CHARSET reply (the subnegotiation body)
	typed     []byte // what the client sent after the reply
	negotiate bool
}

const (
	tIAC, tSB, tSE, tWILL, tDO, tCharset = 255, 250, 240, 251, 253, 42
)

func newCharsetGame(t *testing.T, offer string, negotiate bool) *charsetGame {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &charsetGame{ln: ln, negotiate: negotiate}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		if negotiate {
			c.Write([]byte{tIAC, tWILL, tCharset})
			// read until the client's DO CHARSET, then ask
			buf := make([]byte, 0, 256)
			one := make([]byte, 256)
			for !bytes.Contains(buf, []byte{tIAC, tDO, tCharset}) {
				n, err := c.Read(one)
				if err != nil {
					return
				}
				buf = append(buf, one[:n]...)
			}
			c.Write(append(append([]byte{tIAC, tSB, tCharset, 1}, offer...), tIAC, tSE))
			// the reply: IAC SB CHARSET ACCEPTED|REJECTED name IAC SE
			for {
				i := bytes.Index(buf, []byte{tIAC, tSB, tCharset})
				if i >= 0 {
					if j := bytes.Index(buf[i:], []byte{tIAC, tSE}); j >= 0 {
						g.mu.Lock()
						g.reply = append([]byte(nil), buf[i+3:i+j]...)
						g.mu.Unlock()
						buf = buf[i+j+2:]
						break
					}
				}
				n, err := c.Read(one)
				if err != nil {
					return
				}
				buf = append(buf, one[:n]...)
			}
			g.mu.Lock()
			g.typed = append(g.typed, buf...)
			g.mu.Unlock()
		}
		// "café" with its é as a Latin-1 byte, or as UTF-8 when the client accepted UTF-8
		g.mu.Lock()
		utf := bytes.HasPrefix(g.reply, []byte{2, 'U', 'T', 'F'})
		g.mu.Unlock()
		if utf {
			c.Write([]byte("caf\xc3\xa9 ready\r\n"))
		} else {
			c.Write([]byte("caf\xe9 ready\r\n"))
		}
		one := make([]byte, 256)
		for {
			n, err := c.Read(one)
			g.mu.Lock()
			g.typed = append(g.typed, one[:n]...)
			g.mu.Unlock()
			if err != nil {
				if err != io.EOF {
					return
				}
				return
			}
		}
	}()
	return g
}

func (g *charsetGame) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

func (g *charsetGame) replyIs(want string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return string(g.reply) == "\x02"+want
}

func (g *charsetGame) got() []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]byte(nil), g.typed...)
}

func connectCharset(t *testing.T, g *charsetGame, charset string) (*Engine, *recorder, SessionInfo) {
	t.Helper()
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "cs", Host: "127.0.0.1", Port: g.port(), Charset: charset})
	if err != nil {
		t.Fatal(err)
	}
	return e, r, info
}

func sessionInfo(t *testing.T, e *Engine, id string) SessionInfo {
	t.Helper()
	ss, _ := e.Sessions()
	for _, s := range ss {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no session %s", id)
	return SessionInfo{}
}

func eventuallyInfo(t *testing.T, e *Engine, r *recorder, what string, cond func(SessionInfo) bool) {
	t.Helper()
	eventually(t, r, what, func() bool { return cond(sessionInfo(t, e, "cs")) })
}

// A Latin-1 world, and a game that offers UTF-8 and ISO-8859-1: the world's setting wins the offer,
// the game's 0xE9 is read as é, and what is typed goes out as a Latin-1 byte (an emoji as "?").
func TestLatin1WorldWinsNegotiation(t *testing.T) {
	g := newCharsetGame(t, ";UTF-8;ISO-8859-1", true)
	e, r, _ := connectCharset(t, g, "latin1")
	eventually(t, r, "accepted latin1", func() bool { return g.replyIs("ISO-8859-1") })
	eventually(t, r, "decoded", func() bool { return r.has("café ready") })
	info := sessionInfo(t, e, "cs")
	if info.Charset != "ISO-8859-1" || info.UTF8 || info.CharsetSource != "negotiated" {
		t.Fatalf("info %+v", info)
	}
	e.Head().SendLine("cs", "é😀")
	eventually(t, r, "sent in latin-1", func() bool { return bytes.Contains(g.got(), []byte("\xe9?\r\n")) })
}

func TestDefaultWorldNegotiatesUTF8(t *testing.T) {
	g := newCharsetGame(t, ";ISO-8859-1;UTF-8", true)
	e, r, _ := connectCharset(t, g, "")
	eventually(t, r, "accepted utf-8", func() bool { return g.replyIs("UTF-8") })
	eventually(t, r, "decoded", func() bool { return r.has("café ready") })
	if info := sessionInfo(t, e, "cs"); info.Charset != "UTF-8" || !info.UTF8 || info.CharsetSource != "negotiated" {
		t.Fatalf("info %+v", info)
	}
	// routine: no line about it (/charset shows it)
	time.Sleep(200 * time.Millisecond)
	if r.has("charset: UTF-8") {
		t.Fatal("a routine negotiated charset was announced")
	}
}

// A Latin-1 world whose game offers only UTF-8 gets UTF-8, and is told why.
func TestOverrideNotOffered(t *testing.T) {
	g := newCharsetGame(t, ";UTF-8;US-ASCII", true)
	e, r, _ := connectCharset(t, g, "latin1")
	eventually(t, r, "accepted utf-8", func() bool { return g.replyIs("UTF-8") })
	eventually(t, r, "explained", func() bool { return r.has("The world is set to latin1, but the game did not offer it") })
	if info := sessionInfo(t, e, "cs"); info.Charset != "UTF-8" {
		t.Fatalf("info %+v", info)
	}
}

func TestUnreadableOfferIsRejected(t *testing.T) {
	g := newCharsetGame(t, ";EBCDIC-US;UTF-16", true)
	_, r, _ := connectCharset(t, g, "")
	eventually(t, r, "rejected", func() bool { g.mu.Lock(); defer g.mu.Unlock(); return bytes.Equal(g.reply, []byte{3}) })
}

// A game that never negotiates: the starting charset is what the world says before anything is
// detected, and the bytes decide after.
func TestNoNegotiationDetectsFromText(t *testing.T) {
	g := newCharsetGame(t, "", false)
	e, r, _ := connectCharset(t, g, "")
	eventually(t, r, "decoded", func() bool { return r.has("café ready") })
	eventuallyInfo(t, e, r, "detected", func(i SessionInfo) bool { return i.Charset == "WINDOWS-1252" && i.CharsetSource == "detected" })
	if n := strings.Count(strings.Join(r.text, "\n"), "charset: WINDOWS-1252"); n != 0 {
		t.Fatalf("a detected charset was announced %d times", n)
	}
}

// The world's setting is reported before the connection opens and after a reconnect starts
// the same way; /charset changes this connection only.
func TestOverrideReportedAndPerConnection(t *testing.T) {
	g := newCharsetGame(t, "", false)
	e, r, info := connectCharset(t, g, "cp437")
	if info.Charset != "CP437" || info.CharsetSource != "override" {
		t.Fatalf("at connect %+v", info)
	}
	eventually(t, r, "line", func() bool { return r.has("ready") })
	if err := sessSetOnLoop(e, "cs", "latin1"); err != nil {
		t.Fatal(err)
	}
	if i := sessionInfo(t, e, "cs"); i.Charset != "ISO-8859-1" || i.CharsetSource != "chosen" {
		t.Fatalf("after /charset %+v", i)
	}
	time.Sleep(10 * time.Millisecond)
}

func sessSetOnLoop(e *Engine, world, name string) error {
	var err error
	_ = e.Do(func() { err = e.sessSetCharset(world, name) })
	return err
}

// The world as TinyFugue holds it carries the encoding setting, so /connect, a reconnect and the
// remote-control tools (which all open the TF world) start the same way as the first connect.
func TestTFWorldKeepsEncodingSetting(t *testing.T) {
	g := newCharsetGame(t, "", false)
	e, r, _ := connectCharset(t, g, "latin1")
	eventually(t, r, "line", func() bool { return r.has("ready") })
	var got string
	_ = e.Do(func() {
		w, _ := e.in.World("cs")
		got = w.Charset
	})
	if got != "latin1" {
		t.Fatalf("TF world charset %q", got)
	}
	if encodingSetting("UTF-8") != "auto" || encodingSetting("") != "auto" || encodingSetting("utf-8") != "utf-8" {
		t.Fatal("encodingSetting")
	}
}

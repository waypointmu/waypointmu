// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net"
	"strconv"
	"sync"
	"testing"
)

// nawsGame is a game that asks for NAWS and records every size it is told.
type nawsGame struct {
	ln    net.Listener
	mu    sync.Mutex
	sizes [][2]int
}

func newNAWSGame(t *testing.T) *nawsGame {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &nawsGame{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte{255, 253, 31}) // IAC DO NAWS
		var buf []byte
		b := make([]byte, 256)
		for {
			n, err := c.Read(b)
			if err != nil {
				return
			}
			buf = append(buf, b[:n]...)
			for { // IAC SB NAWS w1 w2 h1 h2 IAC SE
				i := -1
				for k := 0; k+9 <= len(buf); k++ {
					if buf[k] == 255 && buf[k+1] == 250 && buf[k+2] == 31 && buf[k+7] == 255 && buf[k+8] == 240 {
						i = k
						break
					}
				}
				if i < 0 {
					break
				}
				g.mu.Lock()
				g.sizes = append(g.sizes, [2]int{int(buf[i+3])<<8 | int(buf[i+4]), int(buf[i+5])<<8 | int(buf[i+6])})
				g.mu.Unlock()
				buf = buf[i+9:]
			}
		}
	}()
	return g
}

func (g *nawsGame) last() [2]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.sizes) == 0 {
		return [2]int{}
	}
	return g.sizes[len(g.sizes)-1]
}

func (g *nawsGame) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.sizes)
}

// The width the game is told is the window's by default; /wrap N and /set wrapsize=N change it and
// tell the game at once; /set wrap=off falls back to the window's width; the window resizing keeps
// the same rule. The height is always the window's.
func TestNAWSFollowsWrapAndWrapsize(t *testing.T) {
	g := newNAWSGame(t)
	e, r := newEngine(t)
	e.Head().Resize("", 100, 30, false)
	e.Head().SendLine("", "/connect localhost "+strconv.Itoa(g.port()))
	eventually(t, r, "the default width", func() bool { return g.last() == [2]int{100, 30} })

	e.Head().SendLine("", "/wrap 70")
	eventually(t, r, "/wrap 70", func() bool { return g.last() == [2]int{70, 30} })

	e.Head().SendLine("", "/set wrapsize=60")
	eventually(t, r, "/set wrapsize=60", func() bool { return g.last() == [2]int{60, 30} })

	e.Head().Resize("", 120, 40, false) // the window changed: the same rule, the new height
	eventually(t, r, "a resize keeps wrapsize", func() bool { return g.last() == [2]int{60, 40} })

	e.Head().SendLine("", "/set wrap=off")
	eventually(t, r, "wrap off", func() bool { return g.last() == [2]int{120, 40} })

	n := g.count()
	e.Head().SendLine("", "/set wrapspace=3") // nothing about the width: nothing is sent
	e.Head().SendLine("", "/set wrap=on")     // back to wrapsize 60
	eventually(t, r, "wrap on again", func() bool { return g.last() == [2]int{60, 40} })
	if g.count() != n+1 {
		t.Fatalf("%d sizes sent, want %d", g.count(), n+1)
	}
}

func (g *nawsGame) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

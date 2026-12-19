// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	wline "github.com/waypointmu/waypointmu/line"
	wsess "github.com/waypointmu/waypointmu/session"
)

// thinkGame answers "think X" with X and "examine me" with two lines, like a MUSH.
func thinkGame(t *testing.T) int {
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
		defer c.Close()
		c.Write([]byte("Welcome.\r\n"))
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			l := strings.TrimRight(sc.Text(), "\r")
			switch {
			case strings.HasPrefix(l, "think "):
				c.Write([]byte(strings.TrimPrefix(l, "think ") + "\r\n"))
			case l == "examine me":
				c.Write([]byte("Me(#1)\r\nOwner: Me\r\n"))
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// A quiet read on a direct connection (capture.go): the answer comes back to the script and is
// neither shown nor seen by triggers; a script's own principal goes through luaHost.Capture.
func TestCaptureDirect(t *testing.T) {
	port := thinkGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "cap", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("cap|game|Welcome.") })
	got := make(chan []string, 1)
	_ = e.Do(func() {
		luaHost{e: e, w: "cap"}.Capture("cap", "console", []string{"examine me"}, wsess.CaptureOptions{Timeout: 5 * time.Second},
			func(ls []wline.Line, err error) {
				if err != nil {
					t.Error(err)
				}
				got <- wsess.CaptureTexts(ls)
			})
	})
	select {
	case ls := <-got:
		if strings.Join(ls, "|") != "Me(#1)|Owner: Me" {
			t.Fatalf("captured %q", ls)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no capture")
	}
	time.Sleep(50 * time.Millisecond)
	if r.has("Owner: Me") || r.has("SQUATCAP") {
		t.Fatalf("captured lines were shown:\n%s", r.dump())
	}
	// a world with no session fails at once
	_ = e.Do(func() {
		e.capture("nowhere", []string{"x"}, wsess.CaptureOptions{}, func(_ []wline.Line, err error) {
			if err != wsess.ErrCaptureEnded {
				t.Errorf("no session: %v", err)
			}
		})
	})
}

// TestCaptureExported: the app's own Capture works from a goroutine that is not the loop, quiet like
// the script one, and a world with no session fails at once.
func TestCaptureExported(t *testing.T) {
	port := thinkGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "capx", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("capx|game|Welcome.") })
	type res struct {
		texts []string
		err   error
	}
	got := make(chan res, 2)
	// called from this test goroutine, not from the loop
	e.Capture("capx", []string{"examine me"}, wsess.CaptureOptions{Timeout: 5 * time.Second},
		func(ls []wline.Line, err error) { got <- res{wsess.CaptureTexts(ls), err} })
	select {
	case g := <-got:
		if g.err != nil || strings.Join(g.texts, "|") != "Me(#1)|Owner: Me" {
			t.Fatalf("captured %q, %v", g.texts, g.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no capture")
	}
	e.Capture("nowhere", []string{"x"}, wsess.CaptureOptions{},
		func(_ []wline.Line, err error) { got <- res{nil, err} })
	select {
	case g := <-got:
		if g.err != wsess.ErrCaptureEnded {
			t.Fatalf("no session: %v", g.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no answer for a world with no session")
	}
	time.Sleep(50 * time.Millisecond)
	if r.has("Owner: Me") || r.has("SQUATCAP") {
		t.Fatalf("captured lines were shown:\n%s", r.dump())
	}
}

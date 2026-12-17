// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
)

// localhostFamilies is what "localhost" resolves to on this machine.
func localhostFamilies(t *testing.T) (v4, v6 bool) {
	t.Helper()
	ips, err := net.DefaultResolver.LookupIPAddr(context.Background(), "localhost")
	if err != nil {
		t.Skipf("localhost does not resolve: %v", err)
	}
	for _, a := range ips {
		if a.IP.To4() != nil {
			v4 = true
		} else {
			v6 = true
		}
	}
	return
}

// closedPort is a port nothing listens on, on either loopback address.
func closedPort(t *testing.T) int {
	t.Helper()
	for range 20 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		l6, err := net.Listen("tcp", "[::1]:"+strconv.Itoa(port))
		if err == nil {
			l6.Close()
			return port
		}
		if !strings.Contains(err.Error(), "in use") {
			return port
		}
	}
	t.Fatal("no free port")
	return 0
}

func sessionAddr(e *Engine, id string) (addr string) {
	_ = e.Do(func() {
		if s := e.sessions[id]; s != nil {
			addr = s.addr
		}
	})
	return
}

// /connect localhost reaches a game listening only on 127.0.0.1 although localhost may resolve
// to ::1 first; the session's address is the one that answered.
func TestConnectLocalhostReachesIPv4OnlyGame(t *testing.T) {
	if v4, _ := localhostFamilies(t); !v4 {
		t.Skip("localhost has no IPv4 address here")
	}
	g := newFakeGame(t)
	e, r := newEngine(t)
	e.Head().SendLine("", "/connect localhost "+strconv.Itoa(g.port()))
	eventually(t, r, "greeting", func() bool { return r.has("(unnamed1)|game|Welcome to the test game.") })
	if a := sessionAddr(e, "(unnamed1)"); a != "127.0.0.1 "+strconv.Itoa(g.port()) {
		t.Fatalf("connected address %q", a)
	}
}

// Quick connect by name: the same through the window's Connect.
func TestQuickConnectLocalhost(t *testing.T) {
	if v4, _ := localhostFamilies(t); !v4 {
		t.Skip("localhost has no IPv4 address here")
	}
	g := newFakeGame(t)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Host: "localhost", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has(info.ID + "|game|Welcome to the test game.") })
}

// When every address refuses, the session's end detail names each one and why.
func TestConnectAllRefusedListsEveryAddress(t *testing.T) {
	v4, v6 := localhostFamilies(t)
	if !v4 || !v6 {
		t.Skip("localhost needs both families here")
	}
	port := strconv.Itoa(closedPort(t))
	e, r := newEngine(t)
	e.Head().SendLine("", "/connect localhost "+port)
	var detail string
	eventually(t, r, "ended", func() bool {
		ss, _ := e.Sessions()
		if len(ss) == 1 && ss[0].State == "ended" {
			detail = ss[0].EndDetail
			return true
		}
		return false
	})
	if !strings.HasPrefix(detail, "localhost "+port+": ") || !strings.Contains(detail, "::1 Connection refused") ||
		!strings.Contains(detail, "127.0.0.1 Connection refused") {
		t.Fatalf("end detail %q", detail)
	}
	eventually(t, r, "intermediate failure", func() bool { return r.has("% Intermediate connection to (unnamed1) failed:") })
}

// order is the position of the first event named name whose data has key == val (-1: none).
func order(r *recorder, name, key, val string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, ev := range r.evs {
		if m, ok := ev.data.(map[string]any); ok && ev.name == name && m[key] == val {
			return i
		}
	}
	return -1
}

// A connection the user starts comes to the front, and the window hears of the session before
// the "foreground" event that names it (a foreground event for an unknown session cannot be shown).
func TestUserConnectComesToFrontAfterTheSession(t *testing.T) {
	g := newMultiGame(t, "hello\r\n")
	e, r := newEngine(t)
	a, err := e.Connect(WorldSpec{Name: "A", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "A greeted", func() bool { return r.has("A|game|hello") })
	e.Head().SendLine(a.ID, "/connect 127.0.0.1 "+strconv.Itoa(g.port()))
	eventually(t, r, "the typed connect greeted", func() bool { return r.has("(unnamed1)|game|hello") })
	if _, fg := e.Sessions(); fg != "(unnamed1)" {
		t.Fatalf("foreground %q after /connect from the foreground world", fg)
	}
	s, f := order(r, "session", "id", "(unnamed1)"), order(r, "foreground", "session", "(unnamed1)")
	if s < 0 || f < 0 || f < s {
		t.Fatalf("session event at %d, foreground at %d", s, f)
	}
	b, err := e.Connect(WorldSpec{Name: "B", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	if _, fg := e.Sessions(); fg != b.ID {
		t.Fatalf("foreground %q after Connect, want %q", fg, b.ID)
	}
}

// A background connection (the worlds connected at start, /connect -b) never takes the front.
func TestBackgroundConnectKeepsTheFront(t *testing.T) {
	g := newMultiGame(t, "hello\r\n")
	e, r := newEngine(t)
	a, err := e.Connect(WorldSpec{Name: "A", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "A greeted", func() bool { return r.has("A|game|hello") })
	b, err := e.Connect(WorldSpec{Name: "B", Host: "127.0.0.1", Port: g.port(), Background: true})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "B greeted", func() bool { return r.has("B|game|hello") })
	if _, fg := e.Sessions(); fg != a.ID {
		t.Fatalf("foreground %q after a background connect, want %q", fg, a.ID)
	}
	if order(r, "foreground", "session", b.ID) >= 0 {
		t.Fatal("the background world was announced as foreground")
	}
	// connecting it again is a no-op that leaves the front alone too
	if _, err := e.Connect(WorldSpec{Name: "B", Host: "127.0.0.1", Port: g.port(), Background: true}); err != nil {
		t.Fatal(err)
	}
	e.Head().SendLine(a.ID, "/connect -b 127.0.0.1 "+strconv.Itoa(g.port()))
	eventually(t, r, "the -b connect greeted", func() bool { return r.has("(unnamed1)|game|hello") })
	if _, fg := e.Sessions(); fg != a.ID {
		t.Fatalf("foreground %q after /connect -b, want %q", fg, a.ID)
	}
}

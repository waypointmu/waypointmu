// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"strings"
	"sync"
	"testing"
	"time"
)

type notes struct {
	mu   sync.Mutex
	list []ConnectionNote
}

func (n *notes) save(c ConnectionNote) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, c)
	return true, nil
}

func (n *notes) last() ConnectionNote {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.list) == 0 {
		return ConnectionNote{}
	}
	return n.list[len(n.list)-1]
}

func phoneEngine(t *testing.T) (*Engine, *recorder, *notes) {
	t.Helper()
	detectLoopback = true
	t.Cleanup(func() { detectLoopback = false })
	shortSilence(t, 250*time.Millisecond)
	e, r := newEngine(t)
	e.o.Variant = "mobile"
	n := &notes{}
	e.SetConnectionSaver(n.save)
	return e, r, n
}

// An automatic world finds out: TLS where the port speaks it, plain where it does not, whether the
// port talks or says nothing. What worked is saved; a refused certificate is never a reason for plain.
func TestAutomaticTLS(t *testing.T) {
	cert := selfSigned(t)
	for _, c := range []struct {
		name, mode, greeting, kind string
		cert, trusted              bool
	}{
		{"tls", "silent", "Welcome, securely", KindTLS, true, true},
		{"plain", "play", "Welcome, plainly", KindPlain, false, false},
		{"silent plain", "silent", "", KindPlain, false, false},
		{"bad certificate", "silent", "", "", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, r, n := phoneEngine(t)
			crt := &cert
			if !c.cert {
				crt = nil
			}
			p, port := newAutoPort(t, c.mode, crt)
			autoCert(t, e, port, cert, c.trusted)
			if _, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: port,
				Route: &Route{Host: "127.0.0.1", Port: port, Choice: "auto"}}); err != nil {
				t.Fatal(err)
			}
			if c.kind == "" {
				eventually(t, r, "the refusal", func() bool { return sessionInfo(t, e, "w").State == "ended" })
				time.Sleep(500 * time.Millisecond)
				if got := sessionInfo(t, e, "w"); got.EndReason == NeedsPlain || p.conns.Load() != 1 {
					t.Fatalf("fell back after a bad certificate: %+v, conns %d", got, p.conns.Load())
				}
				return
			}
			eventually(t, r, "connected", func() bool { return sessionInfo(t, e, "w").State == "connected" })
			if c.greeting != "" {
				eventually(t, r, "the greeting", func() bool { return r.has(c.greeting) })
			}
			eventually(t, r, "the kind saved", func() bool { return n.last().Kind == c.kind })
			if got := n.last(); got.NowTLS != (c.kind == KindTLS) {
				t.Fatalf("note %+v", got)
			}
		})
	}
}

// A world reached with TLS before never goes to plain by itself: it asks, having sent nothing.
func TestLostTLSIsAsked(t *testing.T) {
	e, r, _ := phoneEngine(t)
	p, port := newAutoPort(t, "play", nil) // a port that no longer speaks TLS
	spec := WorldSpec{Name: "w", Host: "127.0.0.1", Port: port, TLS: true, Character: "Bob", Password: "hunter2",
		Route: &Route{Host: "127.0.0.1", Port: port, Choice: "auto", Secure: true}}
	if _, err := e.Connect(spec); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the question", func() bool { return sessionInfo(t, e, "w").EndReason == NeedsPlain })
	sent := func() string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return string(p.plainGot)
	}
	if strings.Contains(sent(), "hunter2") || r.has("Welcome, plainly") {
		t.Fatalf("it went to plain unasked: %q", sent())
	}
	if _, err := e.AllowPlain("w", false); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the plain connection", func() bool { return r.has("Welcome, plainly") })
	if _, err := e.AllowPlain("w", false); err == nil {
		t.Fatal("a second answer was taken")
	}
}

// A game that is down is not a question.
func TestADeadGameIsNotAsked(t *testing.T) {
	e, r, _ := phoneEngine(t)
	port := closedPort(t)
	if _, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: port, TLS: true,
		Route: &Route{Host: "127.0.0.1", Port: port, Choice: "auto", Secure: true}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "ended", func() bool { return sessionInfo(t, e, "w").State == "ended" })
	time.Sleep(500 * time.Millisecond)
	if got := sessionInfo(t, e, "w"); got.EndReason == NeedsPlain {
		t.Fatalf("%+v", got)
	}
}

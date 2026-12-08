// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"strings"
	"testing"
)

// A claim released late (the extension of a connection that ended stops after the world
// reconnected and the next extension claimed again) must not take the new claim away, and a
// release run twice must not either.
func TestClaimSessionReleaseIsItsOwn(t *testing.T) {
	s := New(Options{})
	old, err := s.ClaimSession("w", "Space.Power", func(Message) {})
	if err != nil {
		t.Fatal(err)
	}
	s.Drop("w") // the connection ended; the world reconnects
	var got []string
	cur, err := s.ClaimSession("w", "Space.Power", func(m Message) { got = append(got, m.Package) })
	if err != nil {
		t.Fatalf("the new connection's extension cannot claim: %v", err)
	}
	old() // the old extension stops now
	_, _ = s.Feed("w", []byte(`Space.Power {"pct":50}`))
	if len(got) != 1 {
		t.Fatalf("a stale release removed the new claim: %v", got)
	}
	cur()
	cur()
	if _, err := s.ClaimSession("w", "Space.Power", func(Message) {}); err != nil {
		t.Fatalf("after release: %v", err)
	}
	// without a Drop, a second claim of the same namespace in the session is refused
	if _, err := s.ClaimSession("w", "Space.Power", func(Message) {}); err != ErrClaimed {
		t.Fatalf("double claim: %v", err)
	}
}

// A session renamed while connected keeps its GMCP state and claims.
func TestRenameKeepsStateAndClaims(t *testing.T) {
	s := New(Options{})
	var got []string
	release, err := s.ClaimSession("w", "Space.Power", func(m Message) { got = append(got, m.Package) })
	if err != nil {
		t.Fatal(err)
	}
	s.Rename("w", "v")
	_, _ = s.Feed("v", []byte(`Space.Power {"pct":50}`))
	if len(got) != 1 {
		t.Fatalf("claim lost in the rename: %v", got)
	}
	release()
	if _, err := s.ClaimSession("v", "Space.Power", func(Message) {}); err != nil {
		t.Fatalf("release after rename: %v", err)
	}
}

// Exact claims cover their own name only, so one may be under another; a prefix claim still
// conflicts with whatever is under or over it.
func TestClaimExact(t *testing.T) {
	s := New(Options{})
	var got []string
	h := func(m Message) { got = append(got, m.Package) }
	for _, p := range []string{"Space.Power.Group", "Space.Power"} {
		if _, err := s.ClaimExact("w", p, h); err != nil {
			t.Fatal(p, err)
		}
	}
	for name, claim := range map[string]func(string, string, func(Message)) (func(), error){"Space.Power": s.ClaimExact, "Space": s.ClaimSession} {
		if _, err := claim("w", name, h); err != ErrClaimed {
			t.Fatal(name, err)
		}
	}
	if _, err := s.ClaimSession("w", "Cobra", h); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimExact("w", "Cobra.Screen", h); err != ErrClaimed {
		t.Fatal("under a prefix claim:", err)
	}
	for _, p := range []string{"Space.Power {}", "Space.Power.Group {}", "Space.Power.Other {}"} {
		if _, err := s.Feed("w", []byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(got, " ") != "Space.Power Space.Power.Group" {
		t.Fatal(got)
	}
}

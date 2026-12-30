// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package attach

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// A relay that answers with another certificate than the one pinned at pairing is not attached to:
// nothing is shown from it, the list says why, and Nudge (the app back in front) does not take it.
func TestARelayWithAnotherCertificateIsRefused(t *testing.T) {
	r := newRig(t)
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	if _, err := s.Pair(r.host, r.port, "home", r.code(t), ""); err != nil {
		t.Fatal(err)
	}
	s.Close()

	other := newRig(t)
	other.e.addSession("w")
	other.e.line("w", "not yours", proto.KindGame)
	q := cfg.Squatters()[0]
	q.Host, q.Port = other.host, other.port // the same address, to the phone, with a new certificate
	if _, err := cfg.SaveSquatter(q); err != nil {
		t.Fatal(err)
	}
	w := &window{}
	s2 := New(Options{Config: cfg, Secrets: s.o.Secrets, Emit: w.emit})
	t.Cleanup(s2.Close)
	s2.Start()
	eventually(t, "a reason", func() bool { l := s2.List(); return len(l) == 1 && l[0].State != SqConnected && l[0].Message != "" })
	l := s2.List()[0]
	t.Logf("state %v: %s", l.State, l.Message)
	if !strings.Contains(strings.ToLower(l.Message), "certificate") && !strings.Contains(strings.ToLower(l.Message), "fingerprint") {
		t.Fatalf("the reason does not name the certificate: %q", l.Message)
	}
	s2.Nudge()
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(w.text(Join(q.ID, "w")), "not yours") || len(s2.Sessions()) != 0 || s2.List()[0].State == SqConnected {
		t.Fatalf("attached to a relay with another certificate: %+v", s2.List())
	}
}

// A forgotten relay stays forgotten: the next start dials nothing and shows nothing of it.
func TestAForgottenRelayIsNotDialledAgain(t *testing.T) {
	r := newRig(t)
	r.e.addSession("w")
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	pr, err := s.Pair(r.host, r.port, "home", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(pr.ID); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2 := New(Options{Config: cfg, Secrets: s.o.Secrets, Emit: (&window{}).emit})
	t.Cleanup(s2.Close)
	s2.Start()
	time.Sleep(200 * time.Millisecond)
	if len(s2.List()) != 0 || len(s2.Sessions()) != 0 {
		t.Fatalf("came back: %+v", s2.List())
	}
	if err := s2.Reconnect(pr.ID); err == nil {
		t.Fatal("a forgotten relay reconnected")
	}
}

// The relay goes away while the app is in the background; coming to the front does not leave the
// sessions looking attached.
func TestARelayLostInTheBackgroundIsShownLost(t *testing.T) {
	r := newRig(t)
	r.e.addSession("w")
	r.e.line("w", "one", proto.KindGame)
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	pr, err := s.Pair(r.host, r.port, "home", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	id := Join(pr.ID, "w")
	eventually(t, "attached", func() bool { return strings.Contains(w.text(id), "one") })
	s.Suspend()
	r.stop()
	_ = s.Resume()
	eventually(t, "shown as lost", func() bool {
		l := s.List()
		in, ok := w.session(id)
		return len(l) == 1 && l[0].State != SqConnected && (!ok || in.Link != "attached")
	})
}
